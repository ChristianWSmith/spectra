// The round list the import writes into meta.json (testdata/sidecar-rounds.json,
// pinned against the Go output by library/sidecar_rounds_test.go): the replay's
// play-the-round bounds and the export interval must read its keys, roundEndTick
// included. Run: node --test src/lib/replay/sidecarRounds.test.js (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

import { roundPlayRange } from '../rounds.js';
import { roundIntervalTicks, clampSpanToLastTick } from './exportSettings.js';

const ROUNDS = JSON.parse(readFileSync(new URL('./testdata/sidecar-rounds.json', import.meta.url), 'utf8'));

test('sidecar rounds carry a numeric roundEndTick on every row', () => {
  for (const r of ROUNDS) assert.ok(Number.isFinite(r.roundEndTick), `round ${r.number}`);
});

test('roundPlayRange reads the sidecar round end', () => {
  assert.deepEqual(roundPlayRange(ROUNDS, 1), { from: 100, to: 999 });
  assert.deepEqual(roundPlayRange(ROUNDS, 3), { from: 2600, to: 5000 });
});

test('roundIntervalTicks over the sidecar rounds ends exclusive of the last round end', () => {
  assert.deepEqual(roundIntervalTicks(ROUNDS, { startRound: 1, endRound: 3 }), { startTick: 100, endTick: 5001 });
  assert.deepEqual(roundIntervalTicks(ROUNDS, { startRound: 2, endRound: 2 }), { startTick: 1000, endTick: 2600 });
});

test('clampSpanToLastTick holds the end to the last replay tick + 1', () => {
  assert.deepEqual(clampSpanToLastTick({ startTick: 100, endTick: 5001 }, 4990), { startTick: 100, endTick: 4991 });
  assert.deepEqual(clampSpanToLastTick({ startTick: 100, endTick: 5001 }, 5000), { startTick: 100, endTick: 5001 });
  assert.equal(clampSpanToLastTick({ startTick: 100, endTick: 5001 }, 50), null);
  assert.deepEqual(clampSpanToLastTick(null, 5000), null);
});
