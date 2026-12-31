import '../../test/compile-worker-node.mjs';
// The component read API (lib/componentruntime/readapi.js): metric reads
// with the five states over the stored-value reads, the live query read,
// navigation, and the error routing into the component's frame.
//
// Run: node --test src/lib/componentreadapi.test.js   (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';

import { createReadApi, metricsByMatch } from './componentruntime/readapi.js';
import { createOwner, isOwnerGone } from './componentruntime/owner.js';
import * as S from './strings/index.js';

const DEFS = [
  { id: 1, name: 'match_adr', scope: 'match' },
  { id: 2, name: 'career_adr', scope: 'profile' },
];

function harness({ values = [], states = [], query = null } = {}) {
  const calls = [];
  const stateCalls = [];
  const reported = [];
  const navs = [];
  const reads = {
    listMetrics: async () => DEFS,
    getMetricValuesForMatch: async (m, ids) => {
      calls.push(['match', m, ids]);
      return values;
    },
    getMetricValuesForRound: async (m, r, ids) => {
      calls.push(['round', m, r, ids]);
      return values;
    },
    getMetricValuesForPlayer: async (s, ids) => {
      calls.push(['player', s, ids]);
      return values;
    },
    getMetricStates: async (scope, id) => {
      stateCalls.push([scope + '-state', id]);
      return states;
    },
    componentQuery: async (sql) => {
      calls.push(['query', sql]);
      return query ? query(sql) : { columns: ['x'], rows: [[1]] };
    },
  };
  const api = createReadApi({ reads, report: (e) => reported.push(e.message), nav: (h) => navs.push(h) });
  return { api, calls, stateCalls, reported, navs };
}

const row = (subjectKey, value) => ({ metricId: 1, subjectKey, dim: '', value, valueKey: '' });

test('a match-grain read for one player is fresh with that player’s value', async () => {
  const { api, calls } = harness({ values: [row('7656', 81.5), row('7657', 60)], states: [{ metricId: 1, state: 'fresh' }] });
  const r = await api.metric('match_adr', { match_id: 5, steam_id: '7656' });
  assert.deepEqual(calls[0], ['match', 5, [1]]);
  assert.equal(r.state, 'fresh');
  assert.equal(r.value, 81.5);
  assert.equal(r.n, undefined, 'the component read carries no sample size');
  assert.deepEqual(r.rows.map((x) => x.subject), ['7656']);
});

// Two matches in one API: match A's metric is behind, match B's is fresh. The
// per-match word answers each match from its own state, so A's behind never
// reaches B (and the library word is not consulted for a match read).
test('a metric behind for match A and fresh for match B reads per match', async () => {
  const statesByMatch = { 5: [{ metricId: 1, state: 'behind' }], 6: [{ metricId: 1, state: 'fresh' }] };
  const valuesByMatch = { 5: [], 6: [row('7656', 81.5)] };
  const calls = [];
  const reads = {
    listMetrics: async () => DEFS,
    getMetricValuesForMatch: async (m, ids) => (ids.length ? valuesByMatch[m] : []),
    getMetricValuesForRound: async () => [],
    getMetricValuesForPlayer: async () => [],
    getMetricStates: async (scope, id) => {
      calls.push([scope, id]);
      return scope === 'match' ? statesByMatch[id] : [];
    },
    componentQuery: async () => ({ columns: [], rows: [] }),
  };
  const api = createReadApi({ reads, report: () => {} });
  const a = await api.metric('match_adr', { match_id: 5 });
  const b = await api.metric('match_adr', { match_id: 6, steam_id: '7656' });
  assert.equal(a.state, 'behind');
  assert.equal(b.state, 'fresh');
  assert.equal(b.value, 81.5);
  assert.deepEqual(calls, [['match', 5], ['match', 6]], 'each match reads its own unit state, and no library-wide state');
});

// A profile (player) read: a career metric behind for one player and fresh
// for another reads per player through metric(), never the library word.
test('a player behind for one player and fresh for another reads per player', async () => {
  const statesByPlayer = { '7656': [{ metricId: 2, state: 'behind' }], '7657': [{ metricId: 2, state: 'fresh' }] };
  const reads = {
    listMetrics: async () => DEFS,
    getMetricValuesForMatch: async () => [],
    getMetricValuesForRound: async () => [],
    // The career bucket (the read passes no steam id): both players' rows.
    getMetricValuesForPlayer: async () => [{ metricId: 2, subjectKey: '7657', dim: '', value: 60, valueKey: '' }],
    getMetricStates: async (scope, id) => (scope === 'player' ? statesByPlayer[id] : []),
    componentQuery: async () => ({ columns: [], rows: [] }),
  };
  const api = createReadApi({ reads, report: () => {} });
  const behind = await api.metric('career_adr', { steam_id: '7656' });
  const fresh = await api.metric('career_adr', { steam_id: '7657' });
  assert.equal(behind.state, 'behind');
  assert.equal(fresh.state, 'fresh');
  assert.equal(fresh.value, 60);
});

test('a read with no bind never reads the library-wide word (refused before it starts)', async () => {
  const { api, stateCalls, calls } = harness({ states: [{ metricId: 2, state: 'behind' }] });
  await api.metric('career_adr', {}).catch(() => {});
  assert.deepEqual(stateCalls, [], 'no state read is made for an unbound read');
  assert.deepEqual(calls, [], 'no stored read either');
});

test('a unit read without a subject returns every fresh row of the unit', async () => {
  const { api } = harness({ values: [row('a', 1), row('b', 2)], states: [{ metricId: 1, state: 'fresh' }] });
  const r = await api.metric('match_adr', { match_id: 5 });
  assert.equal(r.state, 'fresh');
  assert.equal(r.value, null);
  assert.deepEqual(r.rows.map((x) => x.value), [1, 2]);
});

test('a player with no row in a covered unit reads no-data, never a zero', async () => {
  const { api } = harness({ values: [row('other', 3)], states: [{ metricId: 1, state: 'fresh' }] });
  const r = await api.metric('match_adr', { match_id: 5, steam_id: 'missing' });
  assert.equal(r.state, 'no-data');
  assert.equal(r.value, null);
  assert.deepEqual(r.rows, []);
});

test('no rows and a behind state reads behind', async () => {
  const { api } = harness({ values: [], states: [{ metricId: 1, state: 'behind' }] });
  assert.equal((await api.metric('match_adr', { match_id: 5 })).state, 'behind');
});

test('processing wins over a stored row and carries no number', async () => {
  const { api } = harness({ values: [row('a', 9)], states: [{ metricId: 1, state: 'processing' }] });
  const r = await api.metric('match_adr', { match_id: 5, steam_id: 'a' });
  assert.equal(r.state, 'processing');
  assert.equal(r.value, null);
  assert.deepEqual(r.rows, []);
});

test('a failed metric carries the compute error text', async () => {
  const { api } = harness({ values: [], states: [{ metricId: 1, state: 'failed', error: 'no such column' }] });
  const r = await api.metric('match_adr', { match_id: 5 });
  assert.equal(r.state, 'failed');
  assert.equal(r.error, 'no such column');
});

test('without match_id the read is the career bucket, narrowed by steam_id', async () => {
  const { api, calls } = harness({
    values: [{ metricId: 2, subjectKey: 'p', dim: '', value: 77, valueKey: '' }],
    states: [{ metricId: 2, state: 'fresh' }],
  });
  const r = await api.metric('career_adr', { steam_id: 'p' });
  assert.deepEqual(calls[0], ['player', 'p', [2]]);
  assert.equal(r.value, 77);
});

test('a player-bound metric read calls the values binding with the steam id, never the whole bucket', async () => {
  const { api, calls } = harness({
    values: [
      { metricId: 2, subjectKey: 'p', dim: '', value: 77, valueKey: '' },
      { metricId: 2, subjectKey: 'q', dim: '', value: 5, valueKey: '' },
    ],
    states: [{ metricId: 2, state: 'fresh' }],
  });
  const r = await api.metric('career_adr', { steam_id: 'p' });
  assert.deepEqual(calls.filter((c) => c[0] === 'player'), [['player', 'p', [2]]]);
  assert.equal(r.value, 77);
  assert.equal(r.state, 'fresh');
});

test('an unknown metric rejects and is reported to the frame once', async () => {
  const { api, reported } = harness();
  await assert.rejects(api.metric('nope'), { message: S.fill(S.components.metricUnknown, { name: 'nope' }) });
  assert.equal(reported.length, 1);
});

test('an unbound (library-wide) read is refused, never served career values', async () => {
  const { api, calls, reported } = harness();
  await assert.rejects(api.metric('match_adr'), { message: S.components.metricLibraryUnavailable });
  await assert.rejects(api.metric('match_adr', {}), { message: S.components.metricLibraryUnavailable });
  assert.deepEqual(calls, [], 'no stored read was issued');
  assert.equal(reported.length, 2);
});

test('a round-grain read takes the stored rows of that round only', async () => {
  const { api, calls } = harness({ values: [row('ct', 4)], states: [{ metricId: 1, state: 'fresh' }] });
  const r = await api.metric('match_adr', { match_id: 5, round: 3 });
  assert.deepEqual(calls[0], ['round', 5, 3, [1]], 'the round read, not the match read');
  assert.equal(r.state, 'fresh');
  assert.deepEqual(r.rows.map((x) => [x.subject, x.value]), [['ct', 4]]);
});

test('a round read without its match is refused', async () => {
  const { api, reported } = harness();
  await assert.rejects(api.metric('match_adr', { round: 3 }), { message: S.fill(S.components.bindUnset, { name: 'match_id' }) });
  assert.equal(reported.length, 1);
});

test('query returns columns and rows; a refusal rejects and is reported', async () => {
  const ok = harness();
  assert.deepEqual(await ok.api.query('select 1 as x'), { columns: ['x'], rows: [[1]] });
  assert.deepEqual(ok.calls[0], ['query', 'select 1 as x']);
  assert.deepEqual(ok.reported, []);

  const bad = harness({ query: () => ({ err: 'only read statements are allowed' }) });
  await assert.rejects(bad.api.query('delete from x'), { message: 'only read statements are allowed' });
  assert.deepEqual(bad.reported, ['only read statements are allowed']);
});

test('guard reports a thrown handler error and swallows it', () => {
  const { api, reported } = harness();
  const h = api.guard(() => {
    throw new Error('handler boom');
  });
  assert.doesNotThrow(() => h());
  assert.deepEqual(reported, ['handler boom']);
  assert.equal(api.guard((a, b) => a + b)(2, 3), 5, 'a clean handler returns its value');
});

test('guard reports an async rejection once, even when a read already reported it', async () => {
  const { api, reported } = harness({ query: () => ({ err: 'bad sql' }) });
  await api.guard(async () => {
    await api.query('select nope');
  })();
  assert.deepEqual(reported, ['bad sql']);
  await api.guard(async () => {
    throw 'plain string';
  })();
  assert.deepEqual(reported, ['bad sql', 'plain string']);
});

test('navigate takes a hash or a path with a query', () => {
  const { api, navs } = harness();
  api.navigate('/match/5');
  api.navigate({ path: '/match/5/rounds', query: { sel: 3 } });
  assert.deepEqual(navs, ['/match/5', '/match/5/rounds?sel=3']);
});

// ---- the tuple read (getKillTags) ------------------------------------------
// The one stored read that carries a staleness flag: it resolves [rows, behind], the owned
// read passes the tuple through untouched, and the stateful slot's nodata rule reads the
// ROWS — an empty list behind the flag is still no data, never a value holding a flag.
test('getKillTags resolves the [rows, behind] tuple and its slot judges the rows', async () => {
  const scripted = { value: [[{ seq: 1 }], true] };
  const reads = {
    listMetrics: async () => DEFS,
    getMetricValuesForMatch: async () => [],
    getMetricValuesForRound: async () => [],
    getMetricValuesForPlayer: async () => [],
    getMetricStates: async () => [],
    componentQuery: async () => ({ columns: [], rows: [] }),
    getKillTags: async () => scripted.value,
  };
  const api = createReadApi({ reads, report: () => {} });

  const raw = await api.getKillTags(5, 'opening');
  assert.deepEqual(raw, [[{ seq: 1 }], true], 'the tuple reaches the component untouched');

  const slot = api.stateful.getKillTags(5, 'opening');
  await slot.done;
  assert.equal(slot.state, 'value');
  assert.equal(slot.value[1], true, 'the flag rides in the slot value');

  // An empty list is no data whatever the flag says (behind never makes a slot hold data).
  scripted.value = [[], true];
  const behindEmpty = api.stateful.getKillTags(5, 'opening');
  await behindEmpty.done;
  assert.equal(behindEmpty.state, 'nodata');
  scripted.value = [[], false];
  const freshEmpty = api.stateful.getKillTags(5, '');
  await freshEmpty.done;
  assert.equal(freshEmpty.state, 'nodata');
});

test('the API surface is exactly the documented set', () => {
  const { api } = harness();
  // The owned stored-data reads (getMatch … renderReport) are on the surface beside the metric reads:
  // each is the service read of the same name, owner-checked in readapi.js.
  const owned = ['getMatch', 'getScoreboard', 'getRounds', 'getClutches', 'getKillTags', 'getHeatmap', 'getHeatmapKD', 'getUserHeatmap', 'getUserZoneValues', 'getPlayerRefs', 'getMetricValuesForMatch', 'getMetricComputeState', 'getProfile', 'getProfileClutches', 'getCareerTrend', 'getCareerHeatmap', 'getMapHeatmap', 'getZoneValues', 'getCareerZoneValues', 'getMapZoneValues', 'listMetrics', 'listPlayers', 'listMapNames', 'listReportTemplates', 'renderReport'];
  assert.deepEqual(Object.keys(api).sort(), ['cancelUserKindRuns', 'freeDemoCopy', 'guard', 'isHuman', 'listedPlayers', 'metric', 'metricsByMatch', 'navigate', 'onMetricDone', 'query', 'saveCanvasPNG', 'saveText', 'state', 'stateful', ...owned].sort());
  assert.ok(Object.isFrozen(api));
});

// ---- the owned compute-state read (getMetricComputeState) ------------------
// Every state read names its unit (a match or a player). An unscoped call is refused before any backend call.
test('an unscoped owned getMetricComputeState is refused with no backend call', async () => {
  const { api, calls, stateCalls } = harness({ states: [{ metricId: 1, state: 'fresh' }] });
  await assert.rejects(api.getMetricComputeState(), { message: S.components.stateScopeRequired });
  await assert.rejects(api.getMetricComputeState(undefined, undefined), { message: S.components.stateScopeRequired });
  await assert.rejects(api.getMetricComputeState('library', 5), { message: S.components.stateScopeRequired });
  await assert.rejects(api.getMetricComputeState('match', 0), { message: S.components.stateScopeRequired });
  await assert.rejects(api.getMetricComputeState('player', ''), { message: S.components.stateScopeRequired });
  assert.deepEqual(stateCalls, [], 'no state read started');
  assert.deepEqual(calls, [], 'no stored read started');
});

test('a scoped owned getMetricComputeState reads one unit through the state read', async () => {
  const { api, stateCalls } = harness({ states: [{ metricId: 1, state: 'fresh' }] });
  assert.deepEqual(await api.getMetricComputeState('match', '5'), [{ metricId: 1, state: 'fresh' }]);
  await api.getMetricComputeState('player', '7656');
  assert.deepEqual(stateCalls, [['match-state', 5], ['player-state', '7656']]);
});

// ---- the one write (freeDemoCopy) ------------------------------------------
// Freeing a copy deletes bytes for good, so the write asks its frame's confirm
// first: the confirm comes in as a dependency of createReadApi, never as an API
// key (the surface pin above).
test('freeDemoCopy asks for confirmation, then calls the wired write with the match id as a number', async () => {
  const calls = [];
  const asks = [];
  const api = createReadApi({
    reads: {},
    writes: { freeDemoCopy: async (id) => (calls.push(id), 42) },
    report: () => {},
    confirm: async (ask) => (asks.push(ask), true),
  });
  assert.equal(await api.freeDemoCopy('7'), 42);
  assert.deepEqual(calls, [7]);
  // The ask carries the one confirm copy for this operation (strings/library.js).
  assert.deepEqual(asks, [
    { title: S.library.freeCopyConfirmTitle, message: S.library.freeCopyConfirmMsg, confirmLabel: S.library.freeCopy },
  ]);
});

// Cancel is not an error: it resolves false and no write ever starts.
test('freeDemoCopy resolves false and writes nothing when the confirm is declined', async () => {
  const calls = [];
  const api = createReadApi({
    reads: {},
    writes: { freeDemoCopy: async (id) => (calls.push(id), 42) },
    report: () => {},
    confirm: async () => false,
  });
  assert.equal(await api.freeDemoCopy(7), false);
  assert.deepEqual(calls, []);
});

// Fail closed: a surface that wires the write but no prompt gets a loud refusal,
// reported into the frame, never a silent free.
test('freeDemoCopy refuses loudly when no confirm is wired', async () => {
  const calls = [];
  const reported = [];
  const api = createReadApi({
    reads: {},
    writes: { freeDemoCopy: async (id) => (calls.push(id), 42) },
    report: (e) => reported.push(e.message),
  });
  await assert.rejects(api.freeDemoCopy(7), { message: S.components.freeCopyConfirmMissing });
  assert.deepEqual(calls, []);
  assert.deepEqual(reported, [S.components.freeCopyConfirmMissing]);
});

// Ordering: the write check runs before the confirm check, so a surface with
// neither reports the write refusal (no confirm is passed here on purpose).
test('freeDemoCopy refuses when no write is wired', async () => {
  const api = createReadApi({ reads: {}, report: () => {} });
  await assert.rejects(api.freeDemoCopy(7), /cannot change stored data/);
});

// ---- the component-scoped persistence cell (spectra.state) ------------------
// The cell comes in as a dependency of createReadApi (the confirm pattern):
// the frame builds it with the component's identity and its reactive channel;
// the API guards the call and wraps set with the registry's kind rule.
function cellHarness() {
  const made = [];
  const writes = [];
  const cell = (name, initial) => {
    made.push([name, initial]);
    let value = initial;
    return { get: () => value, set: (v) => (writes.push(v), (value = v)) };
  };
  return { cell, made, writes };
}

test('state hands back the frame’s cell for (name, initial), reads and writes running through it', () => {
  const { cell, made, writes } = cellHarness();
  const api = createReadApi({ reads: {}, report: () => {}, cell });
  const c = api.state('filter', '');
  assert.deepEqual(made, [['filter', '']]);
  assert.equal(c.get(), '');
  c.set('kills');
  assert.deepEqual(writes, ['kills']);
  assert.equal(c.get(), 'kills');
  assert.ok(Object.isFrozen(c), 'the cell a component receives is frozen');
});

test('state refuses loudly when no cell is wired (the freeDemoCopy/confirm pattern)', () => {
  const reported = [];
  const api = createReadApi({ reads: {}, report: (e) => reported.push(e.message) });
  assert.throws(() => api.state('filter', ''), { message: S.components.stateUnavailable });
  // Capability first, as freeDemoCopy checks its write before its confirm:
  // a bad name on a surface with no cell reports the missing cell.
  assert.throws(() => api.state('', ''), { message: S.components.stateUnavailable });
  assert.deepEqual(reported, [S.components.stateUnavailable, S.components.stateUnavailable]);
});

test('state refuses a name that is not a non-empty string', () => {
  const { cell, made } = cellHarness();
  const api = createReadApi({ reads: {}, report: () => {}, cell });
  assert.throws(() => api.state('', 'x'), { message: S.components.stateNameRequired });
  assert.throws(() => api.state(42, 'x'), { message: S.components.stateNameRequired });
  assert.throws(() => api.state(null, 'x'), { message: S.components.stateNameRequired });
  assert.deepEqual(made, [], 'a refused name never reaches the cell');
});

test('a set that does not keep the initial kind is refused, never stored', () => {
  const { cell, writes } = cellHarness();
  const api = createReadApi({ reads: {}, report: () => {}, cell });
  const c = api.state('count', 5);
  assert.throws(() => c.set('five'), { message: S.components.stateKindRequired });
  assert.deepEqual(writes, [], 'the refused value never reaches the cell');
  c.set(6);
  assert.deepEqual(writes, [6], 'a value of the initial’s kind goes through');
});

// ---- in-flight dedupe and the series read (S13) -----------------------------
// A stub that counts backend calls the way the app's services do: the stored
// reads are read-cached (a repeat of the same key is a cache hit, not a call);
// the compute-state reads are never cached. A test can hold a read open with a
// deferred so it controls when concurrent reads settle.

function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function countingReads({ values = [], series = [], statesOf = () => [] } = {}) {
  const calls = {};
  const cache = new Map();
  const count = (name) => (calls[name] = (calls[name] || 0) + 1);
  const cached = (name, key, make) => {
    const k = name + JSON.stringify(key);
    if (!cache.has(k)) {
      count(name);
      cache.set(k, make());
    }
    return cache.get(k);
  };
  const reads = {
    listMetrics: async () => DEFS,
    getMetricValuesForMatch: (m, ids) => cached('getMetricValuesForMatch', [m, ids], async () => values),
    getMetricValuesForRound: async () => [],
    getMetricValuesForPlayer: async () => [],
    getMetricComputeState: async () => [],
    getMetricStates: (scope, id) => {
      count('getMetricStates');
      return Promise.resolve(statesOf(scope, id));
    },
    getMetricSeries: (sid, ids) => cached('getMetricSeries', [sid, ids], async () => series),
    componentQuery: async () => ({ columns: [], rows: [] }),
  };
  return { reads, calls };
}

test('two concurrent identical state reads share one backend call', async () => {
  const gate = deferred();
  const { reads, calls } = countingReads();
  reads.getMetricStates = () => {
    calls.getMetricStates = (calls.getMetricStates || 0) + 1;
    return gate.promise;
  };
  const api = createReadApi({ reads, report: () => {} });
  const a = api.metric('match_adr', { match_id: 5 });
  const b = api.metric('match_adr', { match_id: 5 });
  gate.resolve([{ metricId: 1, state: 'fresh' }]);
  const [ra, rb] = await Promise.all([a, b]);
  assert.equal(calls.getMetricStates, 1);
  assert.equal(ra.state, 'no-data');
  assert.equal(rb.state, 'no-data');
});

test('state reads for different units do not dedupe', async () => {
  const { reads, calls } = countingReads();
  const api = createReadApi({ reads, report: () => {} });
  await Promise.all([api.metric('match_adr', { match_id: 5 }), api.metric('match_adr', { match_id: 6 })]);
  assert.equal(calls.getMetricStates, 2);
});

test('a state read is not remembered once it has settled (no TTL)', async () => {
  const { reads, calls } = countingReads();
  const api = createReadApi({ reads, report: () => {} });
  await api.metric('match_adr', { match_id: 5 });
  await api.metric('match_adr', { match_id: 5 });
  assert.equal(calls.getMetricStates, 2);
});

test('a rejected state read is not cached: the next read asks the backend again', async () => {
  let attempts = 0;
  const { reads } = countingReads();
  reads.getMetricStates = async () => {
    attempts += 1;
    if (attempts === 1) throw new Error('boom');
    return [{ metricId: 1, state: 'fresh' }];
  };
  const reported = [];
  const api = createReadApi({ reads, report: (e) => reported.push(e.message) });
  await assert.rejects(api.metric('match_adr', { match_id: 5 }), { message: 'boom' });
  const r = await api.metric('match_adr', { match_id: 5 });
  assert.equal(attempts, 2);
  assert.equal(r.state, 'no-data');
  assert.deepEqual(reported, ['boom']);
});

test('concurrent callers of a rejected read all see the rejection, then the entry clears', async () => {
  const gate = deferred();
  const { reads, calls } = countingReads();
  reads.getMetricStates = () => {
    calls.getMetricStates = (calls.getMetricStates || 0) + 1;
    return gate.promise;
  };
  const api = createReadApi({ reads, report: () => {} });
  const a = api.metric('match_adr', { match_id: 5 });
  const b = api.metric('match_adr', { match_id: 5 });
  gate.reject(new Error('down'));
  await assert.rejects(a, { message: 'down' });
  await assert.rejects(b, { message: 'down' });
  assert.equal(calls.getMetricStates, 1);
});

test('metricsByMatch: one series read, one state read per match, no per-metric value reads', async () => {
  const series = [
    { metricId: 1, matchId: 5, value: 81.5 },
    { metricId: 1, matchId: 6, value: 60 },
  ];
  const states = { 5: [{ metricId: 1, state: 'fresh' }], 6: [{ metricId: 1, state: 'fresh' }] };
  const { reads, calls } = countingReads({ series, statesOf: (scope, id) => states[id] || [] });
  const out = await metricsByMatch(reads, '7656', ['match_adr'], [5, 6]);
  assert.equal(calls.getMetricSeries, 1);
  assert.equal(calls.getMetricStates, 2);
  assert.equal(calls.getMetricValuesForMatch, undefined);
  assert.equal(out.get(5).get('match_adr').value, 81.5);
  assert.equal(out.get(6).get('match_adr').value, 60);
  assert.equal(out.get(5).get('match_adr').state, 'fresh');
  assert.deepEqual(out.get(5).get('match_adr').rows, [{ subject: '7656', dim: '', value: 81.5, valueKey: '' }]);
});

test('metricsByMatch states match metric(): processing, failed, behind and no-data', async () => {
  const series = [{ metricId: 1, matchId: 5, value: 1 }];
  const table = {
    5: [{ metricId: 1, state: 'processing' }, { metricId: 2, state: 'fresh' }],
    6: [{ metricId: 1, state: 'failed', error: 'bad' }],
    7: [{ metricId: 1, state: 'behind' }],
    8: [{ metricId: 1, state: 'no-data' }],
  };
  const { reads } = countingReads({ series, statesOf: (scope, id) => table[id] || [] });
  const out = await metricsByMatch(reads, '7656', ['match_adr'], [5, 6, 7, 8]);
  assert.equal(out.get(5).get('match_adr').state, 'processing');
  assert.equal(out.get(6).get('match_adr').state, 'failed');
  assert.equal(out.get(6).get('match_adr').error, 'bad');
  assert.equal(out.get(7).get('match_adr').state, 'behind');
  assert.equal(out.get(8).get('match_adr').state, 'no-data');
  assert.equal(out.get(8).get('match_adr').value, null);
});

test('metricsByMatch with no metrics or no matches never calls the backend', async () => {
  const { reads, calls } = countingReads();
  const a = await metricsByMatch(reads, '7656', [], [5]);
  const b = await metricsByMatch(reads, '7656', ['match_adr'], []);
  assert.equal(calls.getMetricSeries, undefined);
  assert.equal(calls.getMetricStates, undefined);
  assert.deepEqual([...a.get(5)], []);
  assert.equal(b.size, 0);
});

test('metricsByMatch refuses an unknown metric name', async () => {
  const { reads } = countingReads();
  await assert.rejects(metricsByMatch(reads, '7656', ['nope'], [5]), {
    message: S.fill(S.components.metricUnknown, { name: 'nope' }),
  });
});

test('saveText and saveCanvasPNG call the wired writes, and refuse when none is wired', async () => {
  const calls = [];
  const api = createReadApi({
    reads: {},
    writes: {
      saveText: async (f, m, t) => (calls.push(['text', f, m, t]), '/out/' + f),
      saveCanvasPNG: async (c, f) => (calls.push(['png', c, f]), '/out/' + f),
    },
    report: () => {},
  });
  assert.equal(await api.saveText('a.csv', 'text/csv', 'x,y'), '/out/a.csv');
  assert.equal(await api.saveCanvasPNG('canvas', 'h.png'), '/out/h.png');
  assert.deepEqual(calls, [['text', 'a.csv', 'text/csv', 'x,y'], ['png', 'canvas', 'h.png']]);
  const bare = createReadApi({ reads: {}, report: () => {} });
  await assert.rejects(bare.saveText('a.csv', 'text/csv', ''), /cannot change stored data/);
  await assert.rejects(bare.saveCanvasPNG({}, 'h.png'), /cannot change stored data/);
});

test('a state read shared with a live owner survives the first owner ending: the sharer reads again under its own owner', async () => {
  const { reads, calls } = countingReads();
  const first = createOwner();
  const second = createOwner();
  let dropFirst = null;
  reads.getMetricStates = () => {
    calls.getMetricStates = (calls.getMetricStates || 0) + 1;
    if (calls.getMetricStates === 1) return new Promise((_, reject) => (dropFirst = reject));
    return Promise.resolve([{ metricId: 1, state: 'fresh' }]);
  };
  const apiA = createReadApi({ reads, report: () => {}, owner: first });
  const apiB = createReadApi({ reads, report: () => {}, owner: second });
  const a = apiA.metric('match_adr', { match_id: 5 });
  const b = apiB.metric('match_adr', { match_id: 5 }); // shares the first owner's state read
  for (let i = 0; i < 10; i++) await new Promise((r) => setImmediate(r)); // both reads reach the state read
  assert.equal(calls.getMetricStates, 1, 'the second read shares the first state read');
  first.end();
  // The drainer drops the shared read once its only owner is gone.
  dropFirst(Object.assign(new Error('gone'), { name: 'OwnerGoneError' }));
  await assert.rejects(a, (e) => isOwnerGone(e));
  const rb = await b;
  assert.equal(calls.getMetricStates, 2, 'the live sharer read again under its own owner');
  assert.equal(rb.state, 'no-data');
});

// A map-scoped metric reads its official map's rows (:map_name), never a match's
// or a player's: the map read serves the fresh rows, and a match or player read
// of a map metric is not applicable.
test('a map-bound read serves the named map’s fresh rows (no compute-state read)', async () => {
  const MAP_DEFS = [{ id: 7, name: 'map_matches', scope: 'map' }, ...DEFS];
  const calls = [];
  const reads = {
    listMetrics: async () => MAP_DEFS,
    getMetricValuesForMap: async (name, ids) => {
      calls.push(['map', name, ids]);
      return [{ metricId: 7, subjectKey: '', dim: '', value: 12, valueKey: '' }];
    },
    getMetricValuesForMatch: async () => {
      calls.push(['match']);
      return [];
    },
    getMetricStates: async () => {
      calls.push(['state']);
      return [];
    },
  };
  const api = createReadApi({ reads, report: () => {}, nav: () => {} });
  const r = await api.metric('map_matches', { map_name: 'de_mirage' });
  assert.deepEqual(calls, [['map', 'de_mirage', [7]]]);
  assert.equal(r.state, 'fresh');
  assert.equal(r.value, 12);
});

test('a map metric read under a match is not applicable, never a match read', async () => {
  const MAP_DEFS = [{ id: 7, name: 'map_matches', scope: 'map' }, ...DEFS];
  const calls = [];
  const reads = {
    listMetrics: async () => MAP_DEFS,
    getMetricValuesForMatch: async () => {
      calls.push('match');
      return [];
    },
    getMetricStates: async () => [],
  };
  const api = createReadApi({ reads, report: () => {}, nav: () => {} });
  const r = await api.metric('map_matches', { match_id: 5 });
  assert.equal(r.state, 'not-applicable');
  assert.deepEqual(calls, []);
});
