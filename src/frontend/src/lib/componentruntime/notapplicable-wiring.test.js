// notapplicable-wiring.test.js — the cross-scope metric read (the owner ruling): a player read of a
// match-keyed metric, or a match read of a player-keyed metric, is 'not-applicable' with no error, and
// a same-scope read is unchanged. Covers the raw metric() path and the stateful.metric slot.
//
// Run: node --test src/lib/componentruntime/notapplicable-wiring.test.js   (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';

import { createReadApi } from './readapi.js';
import { createOwner } from './owner.js';

// Two metrics: id 1 keyed to a match (catalog scope 'match'), id 2 keyed to a player (catalog scope 'profile').
const DEFS = [
  { id: 1, name: 'match_adr', scope: 'match', doc: '' },
  { id: 2, name: 'career_adr', scope: 'profile', doc: '' },
];

// A services stub that counts the stored and state reads, so a refused cross-scope read is seen to make none.
function harness({ values = [], states = [] } = {}) {
  const calls = [];
  const reads = {
    listMetrics: async () => DEFS,
    getMetricValuesForMatch: async (...a) => (calls.push(['match-values', ...a]), values),
    getMetricValuesForPlayer: async (...a) => (calls.push(['player-values', ...a]), values),
    getMetricValuesForRound: async (...a) => (calls.push(['round-values', ...a]), values),
    getMetricStates: async (scope, id) => (calls.push(['state', scope, id]), states),
    componentQuery: async () => null,
  };
  const api = createReadApi({ reads, report: () => {}, context: () => ({}), owner: createOwner() });
  return { api, calls };
}

const freshRow = (metricId, subjectKey, value) => ({ metricId, subjectKey, dim: '', value, valueKey: '' });

test('a player read of a match-keyed metric is not-applicable with no error and no backend read', async () => {
  const { api, calls } = harness({ values: [freshRow(1, '76561198000000001', 3)], states: [{ metricId: 1, state: 'fresh' }] });
  const read = await api.metric('match_adr', { steam_id: '76561198000000001' });
  assert.equal(read.state, 'not-applicable');
  assert.equal(read.error, '');
  assert.equal(read.value, null);
  assert.deepEqual(read.rows, []);
  assert.deepEqual(calls, []);
});

test('a match read of a player-keyed metric is not-applicable with no error and no backend read', async () => {
  const { api, calls } = harness({ values: [freshRow(2, '76561198000000001', 4)], states: [{ metricId: 2, state: 'fresh' }] });
  const read = await api.metric('career_adr', { match_id: 5 });
  assert.equal(read.state, 'not-applicable');
  assert.equal(read.error, '');
  assert.equal(read.value, null);
  assert.deepEqual(calls, []);
});

test('a same-scope match read of a match-keyed metric is unchanged (fresh with its value)', async () => {
  const { api } = harness({ values: [freshRow(1, '', 7)], states: [{ metricId: 1, state: 'fresh' }] });
  const read = await api.metric('match_adr', { match_id: 5 });
  assert.equal(read.state, 'fresh');
  assert.equal(read.rows[0].value, 7);
});

test('a same-scope player read of a player-keyed metric is unchanged (fresh for the player)', async () => {
  const sid = '76561198000000001';
  const { api } = harness({ values: [freshRow(2, sid, 4)], states: [{ metricId: 2, state: 'fresh' }] });
  const read = await api.metric('career_adr', { steam_id: sid });
  assert.equal(read.state, 'fresh');
  assert.equal(read.value, 4);
});

test('a match-keyed metric read with no scope on the catalog row defaults to match (a player read is not-applicable)', async () => {
  const api = createReadApi({
    reads: {
      listMetrics: async () => [{ id: 9, name: 'legacy', doc: '' }],
      getMetricValuesForPlayer: async () => [],
      getMetricStates: async () => [],
    },
    report: () => {},
    context: () => ({}),
    owner: createOwner(),
  });
  const read = await api.metric('legacy', { steam_id: '76561198000000001' });
  assert.equal(read.state, 'not-applicable');
});

test('stateful.metric settles a cross-scope read to not-applicable, with no error, and done resolves', async () => {
  const { api } = harness({ values: [], states: [] });
  const slot = api.stateful.metric('match_adr', { steam_id: '76561198000000001' });
  assert.equal(slot.name, 'metric');
  assert.equal(await slot.done, slot);
  assert.equal(slot.state, 'not-applicable');
  assert.equal(slot.value, null);
  assert.equal(slot.error, '');
  assert.equal(slot.cause, null);
});

test('stateful.metric keeps the same-scope word (value) for a same-scope read', async () => {
  const { api } = harness({ values: [freshRow(1, '', 7)], states: [{ metricId: 1, state: 'fresh' }] });
  const slot = api.stateful.metric('match_adr', { match_id: 5 });
  await slot.done;
  assert.equal(slot.state, 'value');
});
