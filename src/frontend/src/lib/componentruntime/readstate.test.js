// readstate.test.js — the stateful parallel set of the whole-record reads (spectra.stateful.*,
// readapi.js StateSlot): the state mapping of one slot, the owner-gone quiet path, and that the raw
// read beside it keeps its return value.
//
// Run: node --test src/lib/componentruntime/readstate.test.js   (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';

import { createReadApi } from './readapi.js';
import { createOwner, OwnerGoneError, OWNER_GONE_MESSAGE } from './owner.js';

const NAMES = [
  'getMatch', 'getMatches', 'getScoreboard', 'getRounds', 'getClutches', 'getKillTags', 'getHeatmap', 'getHeatmapKD',
  'getPlayerRefs', 'getProfile', 'getProfileClutches', 'getCareerTrend', 'getCareerHeatmap', 'getMapHeatmap',
  'getUserHeatmap', 'getUserZoneValues', 'getZoneValues', 'getCareerZoneValues', 'getMapZoneValues',
  'listMetrics', 'listPlayers', 'listMapNames',
];

// A services stub whose every whole-record read answers with `answer(name, args)`, a promise.
// `calls` records each service call by name with its arguments.
function harness(answer, owner) {
  const calls = [];
  const reads = {};
  for (const name of NAMES) {
    reads[name] = (...args) => {
      calls.push([name, args]);
      return answer(name, args);
    };
  }
  const api = createReadApi({ reads, report: () => {}, owner });
  return { api, calls };
}

// Let the slot's settlement run (a read settles on the microtask after its promise).
const flush = () => new Promise((r) => setTimeout(r, 0));

test('the stateful set names every whole-record read plus metric and query, each a function', () => {
  const { api } = harness(async () => ({}));
  const STATEFUL = [...NAMES, 'metric', 'query'];
  assert.deepEqual(Object.keys(api.stateful).sort(), [...STATEFUL].sort());
  for (const name of STATEFUL) assert.equal(typeof api.stateful[name], 'function', name);
  assert.ok(Object.isFrozen(api.stateful));
});

test('a resolved value settles the slot to value, and done resolves with the same slot', async () => {
  const { api } = harness(async () => ({ map: 'de_dust2' }));
  const slot = api.stateful.getMatch(5);
  assert.equal(slot.name, 'getMatch');
  assert.equal(slot.state, 'pending', 'pending while in flight');
  assert.equal(slot.value, null);
  const settled = await slot.done;
  assert.equal(settled, slot, 'done resolves with the slot itself');
  assert.equal(slot.state, 'value');
  assert.deepEqual(slot.value, { map: 'de_dust2' });
  assert.equal(slot.error, '');
});

test('a null or undefined value settles to nodata', async () => {
  for (const v of [null, undefined]) {
    const { api } = harness(async () => v);
    const slot = await api.stateful.getProfile('7656').done;
    assert.equal(slot.state, 'nodata');
    assert.equal(slot.value == null, true, 'the value is the resolved nothing (null or undefined)');
  }
});

test('an empty array settles to nodata, and a non-empty array to value', async () => {
  const empty = harness(async () => []);
  assert.equal((await empty.api.stateful.getRounds(5).done).state, 'nodata');
  const full = harness(async () => [{ round: 1 }]);
  const slot = await full.api.stateful.getRounds(5).done;
  assert.equal(slot.state, 'value');
  assert.deepEqual(slot.value, [{ round: 1 }]);
});

test('a rejection settles to failed, with the message and the cause', async () => {
  const boom = new Error('backend down');
  const { api } = harness(async () => {
    throw boom;
  });
  const slot = await api.stateful.getScoreboard(5, 'kills', true).done;
  assert.equal(slot.state, 'failed');
  assert.equal(slot.error, 'backend down');
  assert.equal(slot.cause, boom);
  assert.equal(slot.value, null);
});

test('an owner-gone refusal before the call leaves the slot pending, with no service call', async () => {
  const owner = createOwner();
  owner.end();
  const { api, calls } = harness(async () => ({}), owner);
  const slot = api.stateful.getMatch(5);
  await flush();
  assert.equal(slot.state, 'pending', 'no state change');
  assert.equal(slot.error, '');
  assert.deepEqual(calls, [], 'the service is not called');
});

test('an owner that ends while the read is in flight leaves the slot pending, not failed', async () => {
  const owner = createOwner();
  const { api } = harness(async () => ({ ok: true }), owner);
  const slot = api.stateful.getMatch(5);
  owner.end();
  await flush();
  assert.equal(slot.state, 'pending', 'the value is dropped, the slot does not settle');
});

test('a service rejecting with the owner-gone error leaves the slot pending, not failed', async () => {
  const { api } = harness(async () => {
    throw new OwnerGoneError();
  });
  const slot = api.stateful.getMatch(5);
  await flush();
  assert.equal(slot.state, 'pending');
  assert.equal(slot.error, '');
  assert.notEqual(slot.error, OWNER_GONE_MESSAGE, 'owner-gone is never a failed message');
});

test('the parallel read passes its arguments through and does not change the raw read', async () => {
  const { api, calls } = harness(async (name, args) => ({ name, args }));
  const raw = await api.getHeatmap(5, 'kill', { side: 'T' });
  assert.deepEqual(raw, { name: 'getHeatmap', args: [5, 'kill', { side: 'T' }] }, 'raw return value is the service value');
  const slot = await api.stateful.getHeatmap(5, 'kill', { side: 'T' }).done;
  assert.equal(slot.state, 'value');
  assert.deepEqual(slot.value, raw, 'the slot carries the same value the raw read returns');
  assert.deepEqual(calls.map((c) => c[0]), ['getHeatmap', 'getHeatmap']);
  assert.deepEqual(calls[1][1], [5, 'kill', { side: 'T' }]);
});

test('the raw read still resolves to a null value unchanged beside the stateful one', async () => {
  const { api } = harness(async () => null);
  assert.equal(await api.getMatch(5), null, 'the raw read keeps its null, not a slot');
  const slot = await api.stateful.getMatch(5).done;
  assert.equal(slot.state, 'nodata');
});

// A disabled metric is never computed, so its read is a failure (the red dot), and the
// error text says why: the same copy the cell's tooltip uses (strings catalog common.metricDisabled).
test('a disabled metric read is a failed read carrying the disabled copy', async () => {
  const { wordOfMetricRead } = await import('./readstate.js');
  const S = await import('../strings/index.js');
  const DISABLED_COPY = S.common.metricDisabled;
  const w = wordOfMetricRead({ state: 'disabled' });
  assert.equal(w.state, 'failed');
  assert.equal(w.error, DISABLED_COPY);
  assert.match(DISABLED_COPY, /turn it on/);
});
