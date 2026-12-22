// Pins the smoke/fire START pairing (areastart.js) that stamps the typed row with the
// sidecar cell key. Run from src/frontend:
//   node --test src/lib/replay/areastart.test.js
import test from 'node:test';
import assert from 'node:assert/strict';
import { pickAreaStart, stampAreaEntity } from './areastart.js';
import { smokeVoxKey } from './smokevoxels.js';

// starts keyed the way loadAreaEnds builds them: `${bucket}:${round}:${tick}` → [{tick, entity, x, y, endTick}].
function startsOf(...recs) {
  const m = new Map();
  for (const { bucket, round, rec } of recs) {
    const k = `${bucket}:${round}:${rec.tick}`;
    m.set(k, [...(m.get(k) || []), rec]);
  }
  return m;
}

// The dev-library pin shape: a smoke detonated at round 2 tick 9634 by entity 309.
const DEV_START = { tick: 9634, entity: 309, x: 308.1206, y: 1671.3548, endTick: 11046 };
const devRow = { bucket: 'smoke', round: 2, tick: 9634, x: 308.1206, y: 1671.3548, entity: 309 };

test('a smoke row takes the entity of its single generic start', () => {
  const starts = startsOf({ bucket: 'smoke', round: 2, rec: DEV_START });
  const stamped = stampAreaEntity(devRow, starts);
  assert.equal(stamped.smokeEntity, 309);
  assert.equal(stamped.fireEntity, undefined);
});

test('the stamped key matches the analysis smoke key for the same round and entity', () => {
  const starts = startsOf({ bucket: 'smoke', round: 2, rec: DEV_START });
  const stamped = stampAreaEntity(devRow, starts);
  // analysis.json's smokes row is [round, entity, ...] and is keyed by smokeVoxKey(round, entity).
  const analysisKey = smokeVoxKey(2, 309);
  assert.equal(smokeVoxKey(stamped.round, stamped.smokeEntity), analysisKey);
});

test('a smoke row with no start keeps no smokeEntity (the circle stays the honest fallback)', () => {
  const stamped = stampAreaEntity(devRow, new Map());
  assert.equal(stamped.smokeEntity, undefined);
  assert.equal(stamped, devRow);
});

test('several smoke starts in one slot are told apart by detonation position', () => {
  const near = { tick: 9634, entity: 309, x: 308, y: 1671, endTick: 11046 };
  const far = { tick: 9634, entity: 310, x: 900, y: 200, endTick: 11046 };
  const starts = startsOf({ bucket: 'smoke', round: 2, rec: near }, { bucket: 'smoke', round: 2, rec: far });
  assert.equal(stampAreaEntity(devRow, starts).smokeEntity, 309);
});

test('an exact distance tie between starts stamps nothing', () => {
  const a = { tick: 9634, entity: 309, x: 300, y: 1671, endTick: 11046 };
  const b = { tick: 9634, entity: 310, x: 316, y: 1671, endTick: 11046 };
  const row = { bucket: 'smoke', round: 2, tick: 9634, x: 308, y: 1671, entity: 309 };
  const starts = startsOf({ bucket: 'smoke', round: 2, rec: a }, { bucket: 'smoke', round: 2, rec: b });
  assert.equal(pickAreaStart(starts, row), null);
  assert.equal(stampAreaEntity(row, starts).smokeEntity, undefined);
});

test('a fire row takes fireEntity from its inferno start, never smokeEntity', () => {
  const fire = { tick: 5000, entity: 77, x: 10, y: 20, endTick: 6000 };
  const starts = startsOf({ bucket: 'fire', round: 1, rec: fire });
  const row = { bucket: 'fire', round: 1, tick: 5000, x: 10, y: 20 };
  const stamped = stampAreaEntity(row, starts);
  assert.equal(stamped.fireEntity, 77);
  assert.equal(stamped.smokeEntity, undefined);
});

test('a non-area row is returned unchanged', () => {
  const row = { bucket: 'detonation', round: 2, tick: 9634, entity: 309 };
  assert.equal(stampAreaEntity(row, startsOf({ bucket: 'smoke', round: 2, rec: DEV_START })), row);
});
