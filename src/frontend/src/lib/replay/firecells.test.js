// lib/replay/firecells.js — the inferno CELL stream's read model (the
// sidecar's fires.json parsed into the renderer's lookup shape and
// queried per playhead tick). Pins:
//   · the wire → Map shape (round+entity key, cells grouped by index,
//     events in tick order);
//   · fail-soft parsing: a malformed document is null (same answer as
//     a 404 — absence), a malformed fire or sample is dropped without
//     touching its siblings (never a fabricated sample);
//   · cellsAt semantics: nothing before a cell's birth, its state at
//     the last event at/before the tick, and NOT burning after its
//     recorded death — the partial extinguish the replay draws.
//
// Run: node --test src/lib/replay/firecells.test.js (from frontend/).
import test from 'node:test';
import assert from 'node:assert/strict';
import { parseFiresDoc, cellsAt, fireCellKey } from './firecells.js';

const DOC = {
  fires: [
    {
      r: 3,
      e: 42,
      s: [
        // (tick, cell, x, y, z, burning) — (tick, cell) order as written
        [100, 0, 10.1, 20.2, 30.3, 1],
        [100, 1, 40, 50, 60, 1],
        [130, 0, 10.1, 20.2, 30.3, 0],
        [140, 1, 40, 50, 60, 0],
        [150, 1, 40, 50, 60, 1], // re-ignite
      ],
    },
    { r: 3, e: 7, s: [[100, 0, 1, 2, 3, 1]] },
    { r: 4, e: 42, s: [[200, 0, 9, 9, 9, 1]] }, // entity id reused next round
  ],
};

test('parseFiresDoc: wire shape → Map keyed by round+entity, cells by index', () => {
  const map = parseFiresDoc(DOC);
  assert.equal(map.size, 3);
  assert.equal(fireCellKey(3, 42), '3:42');
  const cells = map.get('3:42');
  assert.equal(cells.length, 2);
  assert.equal(cells[0].events.length, 2); // cell 0 grouped across ticks (birth + death)
  assert.deepEqual(cells[0].events[0], [100, 10.1, 20.2, 30.3, true]);
  assert.equal(cells[1].events.length, 3);
  // the round scope: the SAME entity id in round 4 is its own entry
  assert.notEqual(map.get(fireCellKey(3, 42)), map.get(fireCellKey(4, 42)));
});

test('parseFiresDoc: malformed document → null (absence, like a 404)', () => {
  assert.equal(parseFiresDoc(null), null);
  assert.equal(parseFiresDoc(undefined), null);
  assert.equal(parseFiresDoc({}), null);
  assert.equal(parseFiresDoc({ fires: 'nope' }), null);
});

test('parseFiresDoc: malformed fires/samples are dropped, siblings survive', () => {
  const map = parseFiresDoc({
    fires: [
      null,
      { r: 'x', e: 2, s: [] }, // bad round
      { r: 1, e: 3 }, // no samples array
      { r: 1, e: 4, s: [[100, 0, 1, 2, 3, 1], [100, 1, 'y', 0, 0, 1], null, [100]] },
      { r: 1, e: 5, s: [[100, -1, 1, 2, 3, 1]] }, // negative cell index
    ],
  });
  assert.equal(map.size, 1); // only e 4, with its one good sample
  const cells = map.get(fireCellKey(1, 4));
  assert.equal(cells.length, 1);
  assert.equal(cells[0].events.length, 1);
  assert.equal(cells[0].events[0][0], 100);
});

test('cellsAt: nothing before a cell\'s birth, state at the last event ≤ tick', () => {
  const map = parseFiresDoc(DOC);
  const cells = map.get('3:42');
  // before every event: not burning (nothing drawn)
  assert.deepEqual(cellsAt(cells, 99), []);
  // birth frame: both cells burning, recorded positions
  assert.deepEqual(cellsAt(cells, 100), [
    { x: 10.1, y: 20.2, z: 30.3 },
    { x: 40, y: 50, z: 60 },
  ]);
  // cell 0 died at 130, cell 1 still burning: the partial extinguish
  assert.deepEqual(cellsAt(cells, 135), [{ x: 40, y: 50, z: 60 }]);
  // cell 1 re-ignites at 150 (change events compose across time)
  assert.deepEqual(cellsAt(cells, 150), [{ x: 40, y: 50, z: 60 }]);
  // after cell 0's death, cell 1 re-ignited at 150 and stays burning —
  // state persists past the stream's last event (the area's recorded
  // end still cuts the row off separately)
  assert.deepEqual(cellsAt(cells, 999), [{ x: 40, y: 50, z: 60 }]);
  // the gap between cell 1's death (140) and re-ignition (150): both
  // dead, nothing drawn
  assert.deepEqual(cellsAt(cells, 149), []);
  // no stream → null (the caller falls back to the fixed-radius circle)
  assert.equal(cellsAt(undefined, 100), null);
  assert.equal(cellsAt(null, 100), null);
});
