// smokevoxels.test.js — the smoke voxel journal read model: the pinned
// frame layout decoded from SYNTHETIC logs built in-test (the wire
// contract — no demo bytes live in the repo), the reconstruction's pins
// (growth inside the bounds the gate established, blocked cells never
// filled, seed-wins, stop-seeding halts growth, determinism), and the
// fail-soft answers that make the renderer's fixed-radius circle the
// absence fallback.
import test from 'node:test';
import assert from 'node:assert/strict';

import {
  smokeVoxKey,
  mortonEncode,
  decodeLog,
  reconstruct,
  parseSmokeVoxDoc,
  journalCellsAt,
  VOX_CELL_U,
  VOX_CENTER,
  VOX_FRAME_TICKS,
} from './smokevoxels.js';

// ---- synthetic journal builder (the pinned payload layout) --------------

function u16(n) {
  return [n & 0xff, (n >> 8) & 0xff];
}

// frame({stop, cells, rejs}) — one journal frame's BYTES: header
// `u16 ordinal | u16 payloadLen` + payload `[stop][flags]` + sections.
// cells: [{x,y,z}]; rejs: [{word, mask}] with mask as [lo, hi] halves.
function frame({ ord = 0, stop = false, cells = null, rejs = null }) {
  const payload = [stop ? 1 : 0, 0];
  if (cells) {
    payload[1] |= 1;
    payload.push(cells.length);
    for (const c of cells) payload.push(c.x, c.y, c.z, 0, 0, 0, 0, 0);
  }
  if (rejs) {
    payload[1] |= 2;
    payload.push(rejs.length & 0xff, (rejs.length >> 8) & 0xff);
    for (const r of rejs) {
      payload.push(r.word & 0xff, (r.word >> 8) & 0xff);
      const [lo, hi] = r.mask;
      payload.push(
        lo & 0xff,
        (lo >>> 8) & 0xff,
        (lo >>> 16) & 0xff,
        (lo >>> 24) & 0xff,
        hi & 0xff,
        (hi >>> 8) & 0xff,
        (hi >>> 16) & 0xff,
        (hi >>> 24) & 0xff,
      );
    }
  }
  payload.push(0); // auxiliary-record count (golden: 0 everywhere)
  return Uint8Array.from([...u16(ord), ...u16(payload.length), ...payload]);
}

function buildLog(frames) {
  let n = 0;
  for (const f of frames) n += f.length;
  const out = new Uint8Array(n);
  let off = 0;
  for (const f of frames) {
    out.set(f, off);
    off += f.length;
  }
  return out;
}

function b64(bytes) {
  return Buffer.from(bytes).toString('base64');
}

// A minimal open-field smoke: a centre seed plus one cell east, three
// z-layers, no rejections, growth never stopped (20 frames).
function openFieldLog({ rejs = null, stopAt = null, seed = null } = {}) {
  const cells = seed || [
    { x: 15, y: 15, z: 14 },
    { x: 15, y: 15, z: 15 },
    { x: 15, y: 15, z: 16 },
    { x: 16, y: 15, z: 15 },
  ];
  const frames = [frame({ ord: 0, cells })];
  for (let ord = 1; ord < 20; ord++) {
    frames.push(
      frame({
        ord,
        stop: stopAt != null && ord >= stopAt,
        rejs: ord === 1 && rejs ? rejs : null,
      }),
    );
  }
  return buildLog(frames);
}

// ---- pins ----------------------------------------------------------------

test('mortonEncode: the pinned X-least-significant mapping', () => {
  assert.equal(mortonEncode(0, 0, 0), 0);
  assert.equal(mortonEncode(1, 0, 0), 1); // X is bit 0
  assert.equal(mortonEncode(0, 1, 0), 2); // Y is bit 1
  assert.equal(mortonEncode(0, 0, 1), 4); // Z is bit 2
  // a full cell round-trips through the journal's world mapping
  const log = buildLog([frame({ ord: 0, cells: [{ x: 5, y: 7, z: 9 }] })]);
  const doc = parseSmokeVoxDoc({
    smokes: [{ r: 1, e: 2, dt: 100, p: [10, 20, 30], log: b64(log) }],
  });
  const cells = journalCellsAt(doc.get(smokeVoxKey(1, 2)), 100);
  assert.equal(cells.length, 1);
  assert.deepEqual(cells[0], {
    x: 10 + (5 - VOX_CENTER) * VOX_CELL_U,
    y: 20 + (7 - VOX_CENTER) * VOX_CELL_U,
    z: 30 + (9 - VOX_CENTER) * VOX_CELL_U,
  });
});

test('decodeLog walks the pinned frame layout', () => {
  const log = buildLog([
    frame({ ord: 0, cells: [{ x: 1, y: 2, z: 3 }, { x: 4, y: 5, z: 6 }] }),
    frame({ ord: 1 }), // heartbeat: [stop 0][flags 0][aux 0]
    frame({ ord: 2, rejs: [{ word: 7, mask: [0x00000005, 0x00000000] }] }),
    frame({ ord: 3, stop: true }),
  ]);
  const frames = decodeLog(log);
  assert.ok(frames, 'a well-formed log decodes');
  assert.equal(frames.length, 4);
  assert.deepEqual(frames[0].cells, [{ x: 1, y: 2, z: 3 }, { x: 4, y: 5, z: 6 }]);
  assert.equal(frames[1].cells.length, 0);
  assert.equal(frames[1].rejs.length, 0);
  assert.equal(frames[2].rejs[0].word, 7);
  assert.equal(frames[2].rejs[0].lo, 5);
  assert.equal(frames[3].stop, true);
});

test('decodeLog refuses any structural violation (never a guessed frame)', () => {
  const good = buildLog([frame({ ord: 0, cells: [{ x: 1, y: 2, z: 3 }] })]);
  // truncated mid-header
  assert.equal(decodeLog(good.slice(0, 3)), null);
  // payload length overruns the bytes
  const overrun = Uint8Array.from(good);
  overrun[2] = 0xff;
  assert.equal(decodeLog(overrun), null);
  // a cell outside the 32³ grid
  assert.equal(
    decodeLog(buildLog([frame({ ord: 0, cells: [{ x: 32, y: 0, z: 0 }] })])),
    null,
  );
  // a rejection word outside the 512-word space
  assert.equal(
    decodeLog(buildLog([frame({ ord: 0, rejs: [{ word: 512, mask: [1, 0] }] })])),
    null,
  );
  // an unknown stop flag
  const badStop = buildLog([frame({ ord: 0, cells: [{ x: 1, y: 1, z: 1 }] })]);
  badStop[4] = 2;
  assert.equal(decodeLog(badStop), null);
});

test('parseSmokeVoxDoc fails soft: malformed answers absence', () => {
  assert.equal(parseSmokeVoxDoc(null), null);
  assert.equal(parseSmokeVoxDoc({}), null);
  assert.equal(parseSmokeVoxDoc({ smokes: 'nope' }), null);
  // a record whose log decodes to nothing is DROPPED, and a document
  // left with no valid record is null (the same answer as a 404)
  assert.equal(parseSmokeVoxDoc({ smokes: [{ r: 1, e: 2, dt: 5, p: [0, 0, 0], log: '!!' }] }), null);
  assert.equal(parseSmokeVoxDoc({ smokes: [{ r: 1, e: 2, dt: 5, p: [0, 0, 0] }] }), null);
  // missing detonation position → dropped (the cells could never be placed)
  const log = openFieldLog();
  assert.equal(parseSmokeVoxDoc({ smokes: [{ r: 1, e: 2, dt: 5, log: b64(log) }] }), null);
});

test('reconstruction: growth fills the open field inside the pinned bounds', () => {
  const dt = 1000;
  const doc = parseSmokeVoxDoc({
    smokes: [{ r: 1, e: 2, dt, p: [0, 0, 0], log: b64(openFieldLog()) }],
  });
  const j = doc.get(smokeVoxKey(1, 2));
  assert.ok(j, 'the journal is present');
  // before detonation: nothing (never drawn early)
  assert.equal(journalCellsAt(j, dt - 1).length, 0);
  // at detonation: the seed, growing monotonically to the final set
  const seedCells = journalCellsAt(j, dt);
  assert.equal(seedCells.length, 4);
  const mid = journalCellsAt(j, dt + 4 * VOX_FRAME_TICKS);
  const end = journalCellsAt(j, dt + 19 * VOX_FRAME_TICKS);
  assert.ok(mid.length > seedCells.length, 'the cloud blooms');
  assert.ok(end.length >= mid.length, 'growth never shrinks (no decay is modeled)');
  // bounds: horizontal ≤144 u from the centre, z inside the seed's
  // own envelope (14..16 → the gate's vertical rule)
  for (const c of end) {
    const r = Math.hypot(c.x, c.y);
    assert.ok(r <= 144, `cell at ${r} u exceeds the 144 u radius`);
    assert.ok(c.z >= (14 - VOX_CENTER) * VOX_CELL_U && c.z <= (16 - VOX_CENTER) * VOX_CELL_U,
      `cell z ${c.z} outside the seed envelope`);
  }
  // bloom: the footprint at +64 ticks (frame 9) is ≥90 % of the final
  // radius (the gate's pin (b), synthetic edition)
  const at64 = journalCellsAt(j, dt + 64);
  const rMax = (cells) => Math.max(...cells.map((c) => Math.hypot(c.x, c.y)));
  assert.ok(rMax(at64) >= 0.9 * rMax(end), 'blooms within 64 ticks');
});

test('reconstruction: a rejection word blocks its cell forever (pin c)', () => {
  const dt = 500;
  const blockedCell = { x: 18, y: 15, z: 15 }; // east of the seed
  const idx = mortonEncode(blockedCell.x, blockedCell.y, blockedCell.z);
  const bit = idx & 63;
  const mask = bit < 32 ? [1 << bit, 0] : [0, 1 << (bit - 32)];
  const rejs = [{ word: idx >> 6, mask }];
  const doc = parseSmokeVoxDoc({
    smokes: [{ r: 2, e: 3, dt, p: [0, 0, 0], log: b64(openFieldLog({ rejs })) }],
  });
  const j = doc.get(smokeVoxKey(2, 3));
  const cells = journalCellsAt(j, dt + 19 * VOX_FRAME_TICKS);
  const blockedWorld = {
    x: (blockedCell.x - VOX_CENTER) * VOX_CELL_U,
    y: (blockedCell.y - VOX_CENTER) * VOX_CELL_U,
    z: (blockedCell.z - VOX_CENTER) * VOX_CELL_U,
  };
  assert.ok(
    !cells.some((c) => c.x === blockedWorld.x && c.y === blockedWorld.y && c.z === blockedWorld.z),
    'growth never enters a cell the journal rejected',
  );
});

test('reconstruction: the seed wins over its own rejection mention (seed-wins)', () => {
  const dt = 500;
  const seedCell = { x: 15, y: 15, z: 15 };
  const idx = mortonEncode(seedCell.x, seedCell.y, seedCell.z);
  const bit = idx & 63;
  const mask = bit < 32 ? [1 << bit, 0] : [0, 1 << (bit - 32)];
  const rejs = [{ word: idx >> 6, mask }];
  const doc = parseSmokeVoxDoc({
    smokes: [{ r: 1, e: 1, dt, p: [0, 0, 0], log: b64(openFieldLog({ rejs })) }],
  });
  const cells = journalCellsAt(doc.get(smokeVoxKey(1, 1)), dt);
  const seedWorld = {
    x: (seedCell.x - VOX_CENTER) * VOX_CELL_U,
    y: (seedCell.y - VOX_CENTER) * VOX_CELL_U,
    z: (seedCell.z - VOX_CENTER) * VOX_CELL_U,
  };
  assert.ok(
    cells.some((c) => c.x === seedWorld.x && c.y === seedWorld.y && c.z === seedWorld.z),
    'a filled cell stays filled — the seed wins',
  );
});

test('reconstruction: stop-seeding halts growth (pin d)', () => {
  const dt = 700;
  const stopAt = 3;
  const doc = parseSmokeVoxDoc({
    smokes: [{ r: 1, e: 4, dt, p: [0, 0, 0], log: b64(openFieldLog({ stopAt })) }],
  });
  const j = doc.get(smokeVoxKey(1, 4));
  const atStop = journalCellsAt(j, dt + stopAt * VOX_FRAME_TICKS);
  const later = journalCellsAt(j, dt + 19 * VOX_FRAME_TICKS);
  assert.deepEqual(
    later.map((c) => [c.x, c.y, c.z]).sort(),
    atStop.map((c) => [c.x, c.y, c.z]).sort(),
    'nothing grows after the first stop-seeding frame',
  );
});

test('reconstruction: the same log reconstructs the same cells (pin e)', () => {
  const dt = 42;
  const mk = () =>
    parseSmokeVoxDoc({
      smokes: [{ r: 3, e: 9, dt, p: [1.5, -2.5, 3], log: b64(openFieldLog()) }],
    });
  const a = mk().get(smokeVoxKey(3, 9));
  const b = mk().get(smokeVoxKey(3, 9));
  assert.deepEqual(
    a.steps.map((s) => [s.tick, [...s.added].sort()]),
    b.steps.map((s) => [s.tick, [...s.added].sort()]),
  );
  assert.deepEqual([...a.final].sort(), [...b.final].sort());
  // and the tick query agrees across backward/forward scrubbing (the
  // forward cache must not leak state between queries)
  const hi = journalCellsAt(a, dt + 19 * VOX_FRAME_TICKS).length;
  const lo = journalCellsAt(a, dt).length;
  const hiAgain = journalCellsAt(a, dt + 19 * VOX_FRAME_TICKS).length;
  assert.equal(hiAgain, hi);
  assert.ok(lo <= hi);
});

test('reconstruct answers absence for a journal with no seed', () => {
  // frames exist but none carries an occupancy list → no cloud, never a
  // fabricated one (the renderer falls back to the circle)
  const empty = buildLog([frame({ ord: 0 }), frame({ ord: 1 })]);
  assert.equal(reconstruct(decodeLog(empty), 10), null);
  assert.equal(parseSmokeVoxDoc({ smokes: [{ r: 1, e: 1, dt: 10, p: [0, 0, 0], log: b64(empty) }] }), null);
});

// ---- Go↔JS cross-pin (the smoke-unity wave) ----------------------------
// testdata/crosspin.json carries a SYNTHETIC journal (built by
// internal/smokevox/crosspin_gen_test.go — no demo bytes) and the cells
// the canonical Go reconstruction produces at sampled ticks. This test
// runs the SAME journal through the JS path: if either implementation
// drifts, its own test fails. Regenerate the fixture only deliberately
// (SMOKEVOX_UPDATE_CROSSPIN=1).

test('cross-pin: the JS reconstruction matches the canonical Go cells', async () => {
  const { readFileSync } = await import('node:fs');
  const fx = JSON.parse(
    readFileSync(new URL('../../../../internal/smokevox/testdata/crosspin.json', import.meta.url), 'utf8'),
  );
  const doc = parseSmokeVoxDoc({ smokes: [{ r: 1, e: 1, dt: fx.detTick, p: [0, 0, 0], log: fx.log }] });
  assert.ok(doc, 'the shared synthetic journal must decode on the JS side');
  const j = doc.get(smokeVoxKey(1, 1));
  for (const s of fx.samples) {
    // journalCellsAt answers WORLD positions; back to grid cells (the
    // fixture's det is the origin) → Morton, the fixture's encoding.
    const got = journalCellsAt(j, s.tick)
      .map((c) => mortonEncode(Math.round(c.x / VOX_CELL_U + VOX_CENTER), Math.round(c.y / VOX_CELL_U + VOX_CENTER), Math.round(c.z / VOX_CELL_U + VOX_CENTER)))
      .sort((a, b) => a - b);
    assert.deepEqual(got, [...s.cells].sort((a, b) => a - b), `cells at tick ${s.tick}`);
  }
});

test('stored cells: the resolved delta stream drives journalCellsAt (carve + regrow)', () => {
  // The sidecar's `cells` field: [tick, added, removed] of Morton indices.
  // The HE carve removes cells at the blast tick and a later added entry
  // restores them (regrow) — the replay draws the same truth visibility
  // stamped against.
  const det = { x: 10, y: -20, z: 30 };
  const c1 = mortonEncode(16, 16, 16);
  const c2 = mortonEncode(17, 16, 16);
  const doc = parseSmokeVoxDoc({
    smokes: [
      {
        r: 2,
        e: 5,
        dt: 100,
        p: [det.x, det.y, det.z],
        log: 'AAAA', // undecodable — `cells` must win and never need the log
        cells: [
          [100, [c1, c2]],
          [150, [], [c1]], // HE carve removes c1
          [150 + 129, [c1]], // regrow: the removal expires
        ],
      },
    ],
  });
  assert.ok(doc, 'a cells-only record parses without a decodable log');
  const j = doc.get(smokeVoxKey(2, 5));
  // journalCellsAt answers world positions → back to grid → Morton.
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
  assert.deepEqual(at(100), [c1, c2].sort((a, b) => a - b));
  assert.deepEqual(at(149), [c1, c2].sort((a, b) => a - b));
  assert.deepEqual(at(150), [c2]); // carved
  assert.deepEqual(at(150 + 128), [c2]); // still carved (D = 128 ticks)
  assert.deepEqual(at(150 + 129), [c1, c2].sort((a, b) => a - b)); // restored
  // backwards scrubbing replays the removals too
  assert.deepEqual(at(100), [c1, c2].sort((a, b) => a - b));
  // an odd cells entry fails soft to the log path (which then fails
  // soft to absence) — never a half-applied stream
  const odd = parseSmokeVoxDoc({ smokes: [{ r: 9, e: 9, dt: 1, p: [0, 0, 0], log: 'AAAA', cells: [['x']] }] });
  assert.equal(odd, null);
});
