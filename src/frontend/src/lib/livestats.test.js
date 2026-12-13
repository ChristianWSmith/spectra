// livestats.test.js — the playhead fold over the producer's contribution
// stream (replay/livestats.js). The rules (what counts, which side, which
// round, the caps) are pinned in Go (internal/integration
// TestGoldenReplayAnalysisStreamEqualsDatabase); these tests pin the sums,
// the tick gate, the ADR denominator and the cursor contract.
import test from 'node:test';
import assert from 'node:assert/strict';

import { liveStats, liveStatsIncremental, createLiveStatsCursor, statsFromStream } from './replay/livestats.js';

const doc = (stats) => ({ fingerprint: 'f', stats });

// One match: A kills B (tick 100), B kills A (tick 300) with C assisting,
// A deals 80 then 50 to B (ticks 90, 250); rounds start at 0 and 200.
const stream = doc({
  kda: [
    [1, 100, 'A', 'B', ''],
    [2, 300, 'B', 'A', 'C'],
  ],
  dmg: [
    [3, 90, 'A', 80],
    [4, 250, 'A', 50],
  ],
  rounds: [
    [0, 1],
    [200, 2],
  ],
});
const stats = statsFromStream(stream);
const ids = ['A', 'B', 'C', 'D'];

test('statsFromStream: a pending or absent stream has no stats', () => {
  assert.equal(statsFromStream(null), null);
  assert.equal(statsFromStream({ fingerprint: 'f' }), null);
});

test('statsFromStream: rows are tick-sorted and rows without a finite tick are dropped', () => {
  const s = statsFromStream(
    doc({
      kda: [
        [9, 500, 'B', '', ''],
        [7, 'x', 'A', '', ''],
        [8, 10, 'A', '', ''],
      ],
      dmg: [],
      rounds: [[0, 1]],
    }),
  );
  assert.deepEqual(
    s.kda.map((r) => r[0]),
    [8, 9],
  );
});

test('the playhead sums only the contributions at or before its tick', () => {
  const before = liveStats(stats, { tick: 99, steamIds: ids });
  assert.equal(before.get('A').k, 0);
  const at = liveStats(stats, { tick: 100, steamIds: ids });
  assert.equal(at.get('A').k, 1);
  assert.equal(at.get('B').d, 1);
  assert.equal(at.get('A').a, 0);
  const end = liveStats(stats, { tick: 1000, steamIds: ids });
  assert.equal(end.get('A').k, 1);
  assert.equal(end.get('A').d, 1);
  assert.equal(end.get('B').k, 1);
  assert.equal(end.get('B').d, 1);
  assert.equal(end.get('C').a, 1);
});

test('ADR divides the playhead damage by the counted rounds started so far', () => {
  assert.equal(liveStats(stats, { tick: 90, steamIds: ids }).get('A').adr, 80);
  assert.equal(liveStats(stats, { tick: 199, steamIds: ids }).get('A').adr, 80);
  assert.equal(liveStats(stats, { tick: 200, steamIds: ids }).get('A').adr, 40);
  assert.equal(liveStats(stats, { tick: 250, steamIds: ids }).get('A').adr, 65);
});

test('ADR is null before any counted round has started (never 0)', () => {
  const rows = liveStats(stats, { tick: -5, steamIds: ids });
  assert.equal(rows.get('A').adr, null);
  assert.equal(rows.get('A').k, 0);
});

test('every roster steam id gets a row; 0 kills is a fact', () => {
  const rows = liveStats(stats, { tick: 0, steamIds: ids });
  assert.deepEqual([...rows.keys()].sort(), ['A', 'B', 'C', 'D']);
  assert.equal(rows.get('D').k, 0);
  assert.equal(rows.get('D').adr, 0);
  assert.equal(liveStats(stats, { tick: -5, steamIds: ids }).get('D').adr, null);
});

test('pending (no current stream): every row is pending with k/d/a/adr null', () => {
  const rows = liveStats(null, { tick: 500, steamIds: ids });
  for (const id of ids) {
    const r = rows.get(id);
    assert.equal(r.pending, true);
    assert.equal(r.k, null);
    assert.equal(r.d, null);
    assert.equal(r.a, null);
    assert.equal(r.adr, null);
  }
});

test('defensive inputs never throw', () => {
  assert.doesNotThrow(() => liveStats({ kda: 'x', dmg: null, rounds: undefined }, { tick: 5 }));
  assert.equal(liveStats(stats, {}).size, 0);
  assert.equal(liveStats(stats, { tick: 'nope', steamIds: ids }).get('A').k, 0);
});

test('incremental: a forward sweep is identical to the pure fold at every tick', () => {
  const cursor = createLiveStatsCursor();
  for (let t = -10; t <= 400; t += 7) {
    const inc = liveStatsIncremental(cursor, stats, { tick: t, steamIds: ids });
    const pure = liveStats(stats, { tick: t, steamIds: ids });
    assert.deepEqual([...inc.entries()], [...pure.entries()], `tick ${t}`);
  }
});

test('incremental: a backward seek rebuilds from zero', () => {
  const cursor = createLiveStatsCursor();
  liveStatsIncremental(cursor, stats, { tick: 400, steamIds: ids });
  const back = liveStatsIncremental(cursor, stats, { tick: 150, steamIds: ids });
  assert.deepEqual([...back.entries()], [...liveStats(stats, { tick: 150, steamIds: ids }).entries()]);
});

test('incremental: a new stream identity rebuilds the cursor', () => {
  const cursor = createLiveStatsCursor();
  liveStatsIncremental(cursor, stats, { tick: 400, steamIds: ids });
  const other = statsFromStream(doc({ kda: [], dmg: [], rounds: [[0, 1]] }));
  const rows = liveStatsIncremental(cursor, other, { tick: 400, steamIds: ids });
  assert.equal(rows.get('A').k, 0);
  assert.equal(rows.get('A').adr, 0);
});

test('incremental: every call returns a fresh Map', () => {
  const cursor = createLiveStatsCursor();
  const a = liveStatsIncremental(cursor, stats, { tick: 400, steamIds: ids });
  const b = liveStatsIncremental(cursor, stats, { tick: 400, steamIds: ids });
  assert.notEqual(a, b);
  assert.deepEqual([...a.entries()], [...b.entries()]);
});

test('incremental: a null stream is pending through the cursor too', () => {
  const cursor = createLiveStatsCursor();
  const rows = liveStatsIncremental(cursor, null, { tick: 400, steamIds: ids });
  assert.equal(rows.get('A').pending, true);
  assert.equal(rows.get('A').k, null);
});
