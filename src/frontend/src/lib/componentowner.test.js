// The owner lifetime of a component read (componentruntime/owner.js): a read
// with a live owner works as before, a read with a dead owner refuses with the
// typed OwnerGoneError before any backend call, an unbound read is refused
// before the library-wide compute state is asked for, and isOwnerGone names
// the typed error.
//
// Run: node --test src/lib/componentowner.test.js   (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';

import { createOwner, isOwnerGone, LIVE_OWNER, OwnerGoneError, OWNER_GONE_MESSAGE } from './componentruntime/owner.js';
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

test('an unbound read is refused before any state read (zero library calls)', async () => {
  const { api, calls, reported } = harness(createOwner());
  await assert.rejects(api.metric('match_adr'), { message: S.components.metricLibraryUnavailable });
  await assert.rejects(api.metric('match_adr', {}), { message: S.components.metricLibraryUnavailable });
  assert.equal(calls.filter((c) => c[0] === 'states').length, 0, 'no state read is made (there is no library-wide one)');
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

test('onEnd runs once when the owner ends; ending again is a no-op; unsubscribe stops the call', () => {
  const owner = createOwner();
  let ends = 0;
  let unsubscribedEnds = 0;
  owner.onEnd(() => ends++);
  const off = owner.onEnd(() => unsubscribedEnds++);
  off();
  owner.end();
  owner.end();
  assert.equal(ends, 1, 'the listener ran once, not per end()');
  assert.equal(unsubscribedEnds, 0, 'an unsubscribed listener is not called');
  assert.equal(owner.alive(), false);
});

test('onEnd on an owner that has already ended runs at once, so no end is missed', () => {
  const owner = createOwner();
  owner.end();
  let ran = 0;
  const off = owner.onEnd(() => ran++);
  assert.equal(ran, 1);
  assert.equal(typeof off, 'function');
  off();
});

test('LIVE_OWNER never ends: onEnd listeners are not called', () => {
  let ran = 0;
  LIVE_OWNER.onEnd(() => ran++);
  LIVE_OWNER.end();
  assert.equal(ran, 0);
  assert.equal(LIVE_OWNER.alive(), true);
});

// A read shared by two owners (one live, one dead) resolves to ONE promise. The dead
// owner's read is refused quietly after the shared read settles; the live one resolves.
test('a shared read: the dead owner rejects quietly with OwnerGoneError, the live owner resolves', async () => {
  let release;
  const gate = new Promise((r) => (release = r));
  const shared = gate.then(() => [{ metricId: 1, subjectKey: 'a', dim: '', value: 81.5, valueKey: '' }]);
  const reads = {
    listMetrics: async () => DEFS,
    getMetricValuesForMatch: () => shared,
    getMetricValuesForRound: async () => [],
    getMetricValuesForPlayer: async () => [],
    getMetricStates: async () => [{ metricId: 1, state: 'fresh' }],
    getMetricSeries: async () => [],
    componentQuery: async () => ({ columns: [], rows: [] }),
  };
  const dead = createOwner();
  const live = createOwner();
  const reported = [];
  const report = (e) => reported.push(e.message);
  const deadApi = createReadApi({ reads, report, nav: () => {}, owner: dead });
  const liveApi = createReadApi({ reads, report, nav: () => {}, owner: live });
  const dp = deadApi.metric('match_adr', { match_id: 5 });
  const lp = liveApi.metric('match_adr', { match_id: 5 });
  await new Promise((r) => setImmediate(r));
  dead.end();
  release();
  await assert.rejects(dp, (e) => e instanceof OwnerGoneError);
  const r = await lp;
  assert.equal(r.state, 'fresh');
  assert.equal(r.rows[0].value, 81.5);
  assert.deepEqual(reported, [], 'the owner-gone refusal is not reported');
});


// ---- the owned stored-data reads (getMatch, …, listMetrics, …) --------------
// The same owner rule as metric()/query(): a dead owner starts no backend call and rejects quietly.
function ownedHarness(owner, gate = null) {
  const calls = [];
  const reported = [];
  const record = (name, value) => async (...args) => {
    calls.push([name, ...args]);
    if (gate) await gate;
    return value;
  };
  const reads = {
    listMetrics: record('listMetrics', DEFS),
    listPlayers: record('listPlayers', []),
    listMapNames: record('listMapNames', ['de_mirage']),
    listReportTemplates: record('listReportTemplates', []),
    getMatch: record('getMatch', { id: 5, map: 'de_mirage' }),
    getScoreboard: record('getScoreboard', []),
    getRounds: record('getRounds', []),
    getClutches: record('getClutches', []),
    getKillTags: record('getKillTags', []),
    getHeatmap: record('getHeatmap', null),
    getHeatmapKD: record('getHeatmapKD', null),
    getUserHeatmap: record('getUserHeatmap', null),
    getUserZoneValues: record('getUserZoneValues', []),
    getPlayerRefs: record('getPlayerRefs', []),
    getMetricValuesForMatch: record('getMetricValuesForMatch', []),
    getMetricStates: record('getMetricStates', []),
    getProfile: record('getProfile', { history: [] }),
    getProfileClutches: record('getProfileClutches', []),
    getCareerTrend: record('getCareerTrend', []),
    getCareerHeatmap: record('getCareerHeatmap', null),
    renderReport: record('renderReport', ''),
  };
  const api = createReadApi({ reads, report: (e) => reported.push(e.message), nav: () => {}, owner });
  return { api, calls, reported };
}

test('an owned match read with a dead owner rejects quietly and starts no backend call', async () => {
  const owner = createOwner();
  const { api, calls, reported } = ownedHarness(owner);
  owner.end();
  await assert.rejects(api.getMatch(5), OwnerGoneError);
  await assert.rejects(api.getClutches(5), OwnerGoneError);
  await assert.rejects(api.getScoreboard(5, 'match_kills', true), OwnerGoneError);
  await assert.rejects(api.getMetricValuesForMatch(5, [1]), OwnerGoneError);
  await assert.rejects(api.getProfile('7656'), OwnerGoneError);
  assert.deepEqual(calls, [], 'no backend call was made');
  assert.deepEqual(reported, [], 'a dead owner is a quiet cancel: no banner report');
});

test('an owned catalogue read with a dead owner rejects quietly and starts no backend call', async () => {
  const owner = createOwner();
  const { api, calls, reported } = ownedHarness(owner);
  owner.end();
  await assert.rejects(api.listMetrics(), OwnerGoneError);
  await assert.rejects(api.listPlayers(''), OwnerGoneError);
  await assert.rejects(api.listMapNames(), OwnerGoneError);
  await assert.rejects(api.listReportTemplates(), OwnerGoneError);
  // The owned state read names its unit; a dead owner refuses before the state read starts.
  await assert.rejects(api.getMetricComputeState('match', 5), OwnerGoneError);
  await assert.rejects(api.getMetricComputeState('player', '7656'), OwnerGoneError);
  assert.deepEqual(calls, [], 'no catalogue or state call was made');
  assert.deepEqual(reported, []);
});

test('an owned read with a live owner returns the service value, and the owner reaches the drainer read', async () => {
  const owner = createOwner();
  const { api, calls, reported } = ownedHarness(owner);
  assert.equal((await api.getMatch(5)).map, 'de_mirage');
  assert.deepEqual(await api.listMapNames(), ['de_mirage']);
  await api.getMetricValuesForMatch('5', [1]);
  const valueCall = calls.find((c) => c[0] === 'getMetricValuesForMatch');
  assert.equal(valueCall[1], 5, 'the match id is a number');
  assert.equal(valueCall[3], owner, 'the owner is passed to the drainer read');
  assert.deepEqual(reported, []);
});

test('an owned read that settles after its owner ended gets the quiet refusal, not the value', async () => {
  let release;
  const gate = new Promise((r) => (release = r));
  const owner = createOwner();
  const { api, calls, reported } = ownedHarness(owner, gate);
  const p = api.getMatch(5);
  await new Promise((r) => setImmediate(r));
  owner.end();
  release();
  await assert.rejects(p, (e) => e instanceof OwnerGoneError);
  assert.equal(calls.length, 1, 'the call had started before the owner ended (cached reads are not cancelled)');
  assert.deepEqual(reported, [], 'the refusal is quiet');
});

// ---- navigation and onMetricDone after the owner ends -----------------------
// The owner ending is the frame's teardown. A navigate after it is a quiet no-op (no throw, no
// banner, no hash change); a live owner navigates as before. onMetricDone is removed with the owner.

test('navigate with a live owner calls the navigate of the frame', () => {
  const owner = createOwner();
  const navs = [];
  const api = createReadApi({ reads: {}, report: () => {}, nav: (h) => navs.push(h), owner });
  api.navigate('/match/5');
  api.navigate({ path: '/match/6', query: { sel: 2 } });
  assert.deepEqual(navs, ['/match/5', '/match/6?sel=2']);
});

test('navigate after the owner ended does not navigate and does not throw', () => {
  const owner = createOwner();
  const navs = [];
  const reported = [];
  const api = createReadApi({ reads: {}, report: (e) => reported.push(e), nav: (h) => navs.push(h), owner });
  owner.end();
  assert.doesNotThrow(() => api.navigate('/match/7'));
  assert.doesNotThrow(() => api.navigate({ path: '/match/8' }));
  assert.deepEqual(navs, [], 'the navigate of the frame is never called');
  assert.deepEqual(reported, [], 'the refusal is quiet: no banner');
});

test('onMetricDone with a live owner fires its listener', () => {
  const owner = createOwner();
  const listeners = new Set();
  const reads = { onMetricDone: (cb) => (listeners.add(cb), () => listeners.delete(cb)) };
  const api = createReadApi({ reads, report: () => {}, owner });
  let fired = 0;
  api.onMetricDone(() => fired++);
  for (const cb of [...listeners]) cb();
  assert.equal(fired, 1);
  assert.equal(listeners.size, 1, 'the listener is kept while the owner lives');
});

test('onMetricDone listener is removed when the owner ends', () => {
  const owner = createOwner();
  const listeners = new Set();
  const reads = { onMetricDone: (cb) => (listeners.add(cb), () => listeners.delete(cb)) };
  const api = createReadApi({ reads, report: () => {}, owner });
  api.onMetricDone(() => {});
  assert.equal(listeners.size, 1);
  owner.end();
  assert.equal(listeners.size, 0, 'the service listener is gone once the owner ended');
});

test('onMetricDone after the owner ended keeps no listener and returns a no-op unsubscribe', () => {
  const owner = createOwner();
  const listeners = new Set();
  let subscribed = 0;
  const reads = {
    onMetricDone: (cb) => {
      subscribed++;
      listeners.add(cb);
      return () => listeners.delete(cb);
    },
  };
  const api = createReadApi({ reads, report: () => {}, owner });
  owner.end();
  const off = api.onMetricDone(() => {});
  assert.equal(subscribed, 0, 'no service listener is registered for an ended owner');
  assert.equal(listeners.size, 0);
  assert.doesNotThrow(() => off());
});

test('the returned unsubscribe removes the listener at once, and is safe after the owner ends', () => {
  const owner = createOwner();
  const listeners = new Set();
  const reads = { onMetricDone: (cb) => (listeners.add(cb), () => listeners.delete(cb)) };
  const api = createReadApi({ reads, report: () => {}, owner });
  const off = api.onMetricDone(() => {});
  off();
  assert.equal(listeners.size, 0, 'removed at once');
  api.onMetricDone(() => {});
  off();
  owner.end();
  assert.equal(listeners.size, 0, 'a second unsubscribe after the end does nothing');
});
