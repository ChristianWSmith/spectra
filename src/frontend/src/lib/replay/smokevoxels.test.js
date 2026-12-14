// Tests for lib/replay/smokevoxels.js: the analysis `smokes` rows → the cloud
// the renderer draws. The producer computes the cells (internal/smokerule,
// internal/smokevox); these tests pin only Replay's read of them.
import test from 'node:test';
import assert from 'node:assert/strict';

import {
  smokeVoxKey,
  parseSmokeVoxRows,
  journalCellsAt,
  VOX_CELL_U,
  VOX_CENTER,
} from './smokevoxels.js';

// mortonEncode mirrors the Go encoder (X least significant): the test's own
// reading of a cell back to its index, for asserting the drawn cloud.
function mortonEncode(x, y, z) {
  const spread = (v) => {
    let r = 0;
    for (let i = 0; i < 5; i++) if (v & (1 << i)) r |= 1 << (3 * i);
    return r;
  };
  return spread(x) | (spread(y) << 1) | (spread(z) << 2);
}

test('smokeVoxKey joins round and projectile entity', () => {
  assert.equal(smokeVoxKey(2, 5), '2:5');
});

test('stored cells: the resolved delta stream drives journalCellsAt (carve + regrow)', () => {
  // The analysis row's cells: [tick, added, removed] of Morton indices. The HE
  // carve removes cells at the blast tick and a later added entry restores them
  // (regrow) — the replay draws the same truth visibility stamped against.
  const det = { x: 10, y: -20, z: 30 };
  const c1 = mortonEncode(16, 16, 16);
  const c2 = mortonEncode(17, 16, 16);
  const rows = parseSmokeVoxRows([
    [2, 5, 100, 0, det.x, det.y, det.z, [
      [100, [c1, c2]],
      [150, [], [c1]],
      [150 + 129, [c1]],
    ]],
  ]);
  assert.ok(rows, 'a row with a cell stream parses');
  const j = rows.get(smokeVoxKey(2, 5));
  const at = (t) =>
    journalCellsAt(j, t)
      .map((c) =>
        mortonEncode(
          Math.round((c.x - det.x) / VOX_CELL_U + VOX_CENTER),
          Math.round((c.y - det.y) / VOX_CELL_U + VOX_CENTER),
          Math.round((c.z - det.z) / VOX_CELL_U + VOX_CENTER),
        ),
      )
      .sort((a, b) => a - b);
  const both = [c1, c2].sort((a, b) => a - b);
  assert.deepEqual(at(99), []);
  assert.deepEqual(at(100), both);
  assert.deepEqual(at(149), both);
  assert.deepEqual(at(150), [c2]);
  assert.deepEqual(at(150 + 128), [c2]);
  assert.deepEqual(at(150 + 129), both);
  assert.deepEqual(at(100), both, 'backwards scrubbing replays the removals too');
});

test('parseSmokeVoxRows drops malformed rows and answers null when none survive', () => {
  assert.equal(parseSmokeVoxRows(null), null);
  assert.equal(parseSmokeVoxRows([]), null);
  assert.equal(parseSmokeVoxRows([[2, 5, 100, 0, 1, 2, 3]]), null, 'short row');
  assert.equal(parseSmokeVoxRows([[2, 5, 100, 0, 1, 2, 3, [['x']]]]), null, 'odd cell entry');
  assert.equal(parseSmokeVoxRows([[2, 5, 100, 0, 1, 2, 3, []]]), null, 'no cells is no cloud');
});

test('an expiry of null reads as never observed (0)', () => {
  const rows = parseSmokeVoxRows([[1, 1, 10, null, 0, 0, 0, [[10, [0]]]]]);
  assert.equal(rows.get(smokeVoxKey(1, 1)).expTick, 0);
});
