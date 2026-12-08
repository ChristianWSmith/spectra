// Recorded lingering-area ends (lib/replay/world.js loadAreaEnds +
// stampAreaEnd): the demo's `smokegrenade_expired` / `inferno_expire`
// generic rows pair to their START rows by entityid + round (the CS2.md
// pairing) and stamp `areaEndTick` onto the typed smoke/fire row — the
// absolute end the renderer's areaOwnEndTick prefers over its measured
// fallback. Pins:
//   · the PAIRING: entityid + round → the right end tick, bridged to the
//     typed row by (bucket, round, tick);
//   · the honest ABSENCE: every row that cannot pair carries NO field
//     (never a stamped 0), including a non-area row sharing the smoke's
//     round+tick, a cross-round expire and an expire preceding its start;
//   · the EXPLICIT page (the store's default 500 would truncate a name
//     the dev pool measured up to 774 rows in one match);
//   · fail-soft: a rejected read stamps nothing for its pair and never
//     fails the load.
//
// Run: node --test src/lib/world-area-ends.test.js (from frontend/; the
// lib test glob src/lib/*.test.js picks it up too).
import test from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { installEsmDirHook } from '../../test/esm-dir-hook.mjs';

installEsmDirHook();

// world.js → services.js → the generated bindings: the real bindings talk
// to a live Wails backend, so redirect them to the test stubs before the
// module graph loads (hooks are per-process, this file runs alone — the
// world-hydration.test.js pattern).
const stub = (name) => new URL(`../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) {
      return { url: stub('bindings.mjs'), shortCircuit: true };
    }
    return nextResolve(specifier, context);
  },
});

const bindings = await import('../../test/stubs/bindings.mjs');
const { loadWorld } = await import('./replay/world.js');

// The typed anchor rows: every smoke/fire row matches its generic start
// row on (bucket, round, tick). The kill at the SAME round+tick as the
// smoke at 500 pins that the stamp never reaches a non-area row.
const ROWS = [
  { id: 1, seq: 1, tick: 100, round: 1, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: 50, posY: 50 },
  { id: 2, seq: 2, tick: 200, round: 1, kind: 'grenade', attacker: '1', weapon: 'Molotov', posX: 60, posY: 60 },
  { id: 3, seq: 3, tick: 400, round: 1, kind: 'grenade', attacker: '1', weapon: 'Incendiary Grenade', posX: 70, posY: 70 },
  { id: 4, seq: 4, tick: 500, round: 1, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: 80, posY: 80 },
  { id: 5, seq: 5, tick: 500, round: 1, kind: 'kill', attacker: '1', victim: '2', weapon: 'ak47', posX: 80, posY: 80 },
  { id: 6, seq: 6, tick: 700, round: 1, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: 90, posY: 90 },
  { id: 7, seq: 7, tick: 800, round: 1, kind: 'grenade', attacker: '1', weapon: 'Molotov', posX: 95, posY: 95 },
];

// The generic rows by name — payloads shaped like the extractor's raw
// game-event JSON: `entityid` is the game event's OWN field (the pairing
// key). Row-by-row intent is noted beside each entry.
const GENERIC = {
  smokegrenade_detonate: [
    { rowId: 11, tick: 100, round: 1, payloadJson: '{"entityid":7}' }, // → row 1
    { rowId: 12, tick: 500, round: 1, payloadJson: '{"entityid":9}' }, // → row 4 (the kill at 500 stays out)
    { rowId: 13, tick: 700, round: 1, payloadJson: '{"entityid":12}' }, // its expire lands in round 2 → no pair
  ],
  smokegrenade_expired: [
    { rowId: 21, tick: 1512, round: 1, payloadJson: '{"entityid":7}' },
    { rowId: 22, tick: 1600, round: 1, payloadJson: '{"entityid":9}' },
    { rowId: 23, tick: 1812, round: 2, payloadJson: '{"entityid":12}' }, // wrong round for its start
    { rowId: 24, tick: 900, round: 1, payloadJson: '{}' }, // no entityid → never pairs
  ],
  inferno_startburn: [
    { rowId: 31, tick: 200, round: 1, payloadJson: '{"entityid":11}' }, // → row 2, extinguished at +100
    { rowId: 32, tick: 800, round: 1, payloadJson: '{"entityid":13}' }, // its expire PRECEDES it → no pair
  ],
  inferno_expire: [
    { rowId: 41, tick: 300, round: 1, payloadJson: '{"entityid":11}' },
    { rowId: 42, tick: 750, round: 1, payloadJson: '{"entityid":13}' },
  ],
};

// scriptWorld — reset the call log and script every world read (the
// world-hydration.test.js harness): no bounces → the detail reads never
// run; buytime_ended answers [] (the kit evidence's empty-boundary path).
function scriptWorld() {
  bindings.resetCalls();
  bindings.handlers.GetEvents = () => ROWS.map((r) => ({ ...r }));
  bindings.handlers.GetDropDetails = () => [];
  bindings.handlers.GetEvent = () => null;
  bindings.handlers.GetEventDetails = () => [];
  bindings.handlers.GetGenericEvents = (id, name) =>
    (GENERIC[name] || []).map((r) => ({ matchId: id, name, ...r }));
}

function load() {
  return loadWorld({ matchId: 7, players: [], stateIndex: null, ticks: null, tickRate: 64 });
}

function rowsById(world) {
  return new Map(world.rows.map((r) => [r.id, r]));
}

test('loadWorld stamps the recorded area end on PAIRED smoke/fire rows (entityid + round)', async () => {
  scriptWorld();
  const world = await load();
  const byId = rowsById(world);
  assert.equal(world.rows.length, ROWS.length, 'every anchor row survives normalization');
  assert.equal(byId.get(1).areaEndTick, 1512, 'the smoke takes its recorded smokegrenade_expired tick');
  assert.equal(
    byId.get(2).areaEndTick,
    300,
    'the extinguished fire takes its EARLY inferno_expire (+100), never the 450-tick window',
  );
  assert.equal(byId.get(4).areaEndTick, 1600, 'a second pair in the same round stamps its own end');
});

test('rows that cannot honestly pair carry NO areaEndTick (absent, never a stamped 0)', async () => {
  scriptWorld();
  const world = await load();
  const byId = rowsById(world);
  const cases = [
    [3, 'no startburn row for it at all'],
    [5, 'a kill at the same round+tick is never stamped (the stamp is bucket-scoped)'],
    [6, 'its expire lands in ANOTHER round → the round-scoped key never matches'],
    [7, 'its expire PRECEDES the start → not this area’s end'],
  ];
  for (const [id, why] of cases) {
    const row = byId.get(id);
    assert.ok(row, `row ${id} present`);
    assert.equal('areaEndTick' in row, false, `row ${id} must stay unstamped: ${why}`);
  }
  // the unstamped rows keep every other field (the stamp is additive)
  assert.equal(byId.get(3).bucket, 'fire', 'the row itself is untouched');
});

test('the area-end reads pass an EXPLICIT page (the store default 500 would truncate)', async () => {
  scriptWorld();
  await load();
  const areaNames = new Set([
    'smokegrenade_detonate',
    'smokegrenade_expired',
    'inferno_startburn',
    'inferno_expire',
  ]);
  const reads = bindings.calls.filter((c) => c.method === 'GetGenericEvents' && areaNames.has(c.args[1]));
  assert.equal(reads.length, 4, 'one read per AREA_END_JOBS name');
  for (const c of reads) {
    assert.equal(c.args[2], -1, 'round -1 = every round in ONE call');
    assert.ok(
      c.args[3] >= 774,
      `explicit page ≥ the densest measured single-name count (774 rows/match), got ${c.args[3]}`,
    );
  }
});

test('a rejected area-end read fails soft: no stamp for that pair, the load still resolves', async () => {
  scriptWorld();
  bindings.handlers.GetGenericEvents = (id, name) => {
    if (name === 'smokegrenade_expired') return Promise.reject(new Error('read failed'));
    return (GENERIC[name] || []).map((r) => ({ matchId: id, name, ...r }));
  };
  const world = await load();
  const byId = rowsById(world);
  assert.equal(world.rows.length, ROWS.length, 'a failed side channel never fails the load');
  assert.equal('areaEndTick' in byId.get(1), false, 'the smoke stays unstamped (fallback lifetime applies)');
  assert.equal('areaEndTick' in byId.get(4), false, '…for every smoke in that pair');
  assert.equal(byId.get(2).areaEndTick, 300, 'the fire pair (a different read) still stamps');
});

// The fire FLAME-OUT channel (sidecar fires.json `o` → row.fireOutTick):
// loadFireCells fetches the document over HTTP (not the bindings), so
// this harness stubs global fetch — /fires answers, everything else 404s
// (the tracks channel stays absent, exactly like a match without it).
// Row 2's fire (entity 11) is stamped, row 3's (entity 13) is not: a
// document written before the field existed must leave the row EXACTLY
// as it is today (the renderer's end logic runs unchanged), and only a
// fire row can ever take the stamp.
const realFetch = globalThis.fetch;
function stubFires(doc) {
  globalThis.fetch = async (url) =>
    String(url).endsWith('/fires')
      ? { ok: true, json: async () => doc }
      : { ok: false, status: 404 };
}

test('a fire\'s flame-out stamp rides onto its row through fireEntity; absence stamps nothing', async () => {
  scriptWorld();
  stubFires({
    fires: [
      { r: 1, e: 11, s: [[200, 0, 60, 60, 0, 1], [250, 0, 60, 60, 0, 0]], o: 250 },
      { r: 1, e: 13, s: [[800, 0, 95, 95, 0, 1]] }, // pre-`o` fire: no stamp
    ],
  });
  try {
    const world = await load();
    const byId = rowsById(world);
    assert.equal(byId.get(2).fireEntity, 11, 'the entity stamp is the bridge (unchanged)');
    assert.equal(byId.get(2).fireOutTick, 250, 'the flame-out lands on the stamped fire row');
    assert.equal(byId.get(2).areaEndTick, 300, 'the paired expire is NOT overwritten (both recorded ends ride)');
    assert.equal('fireOutTick' in byId.get(7), false, 'a document without `o` stamps nothing (old parse → today\'s end)');
    assert.equal('fireOutTick' in byId.get(1), false, 'a smoke never takes a fire stamp');
    assert.equal('fireOutTick' in byId.get(5), false, 'a non-area row never takes it');
    assert.equal('fireOutTick' in byId.get(3), false, 'a fire with no entity stamp has nothing to join');
    assert.equal('fireEntity' in byId.get(3), false, '…and keeps no entity stamp either (unchanged)');
    // The cells projection still reaches the renderer unchanged.
    assert.ok(world.fires && world.fires.get('1:11'), 'world.fires stays the cells Map the renderer queries');
    assert.equal(world.fires.get('1:11').length, 1, 'its one cell');
  } finally {
    globalThis.fetch = realFetch;
  }
});

test('no fires channel at all → no fireOutTick anywhere (absence is today\'s behavior)', async () => {
  scriptWorld();
  const world = await load(); // real fetch → relative URL fails → fail-soft null
  for (const r of world.rows) {
    assert.equal('fireOutTick' in r, false, `row ${r.id} must stay unstamped without the channel`);
  }
  assert.equal(world.fires, null, 'no channel → no cell stream (the fixed-radius circle)');
});

// SAME-SLOT COLLISIONS: two starts of one bucket on one round+tick (the
// de_anubis round 2 tick 12488 pair: fire entity 158 at (166.31, 493.49)
// expiring 12938, fire entity 264 at (-83, 99) flaming out 12840). Each
// typed row must take ITS start (entity, end, flame-out) — chosen by the
// nearest position to the typed row's detonation x/y — whatever order the
// generic rows come back in. Without a usable position the slot stays
// unknown: no stamp, never a guessed one.
function loadSlot(rows, generic) {
  scriptWorld();
  bindings.handlers.GetEvents = () => rows.map((r) => ({ ...r }));
  bindings.handlers.GetGenericEvents = (id, name) =>
    (generic[name] || []).map((r) => ({ matchId: id, name, ...r }));
  return load();
}

const ANUBIS_FIRE_ROWS = [
  { id: 101, seq: 1, tick: 12488, round: 2, kind: 'grenade', attacker: '1', weapon: 'Molotov', posX: 166.31, posY: 493.49 },
  { id: 102, seq: 2, tick: 12488, round: 2, kind: 'grenade', attacker: '1', weapon: 'Molotov', posX: -83, posY: 99 },
];
const ANUBIS_FIRE_STARTS = [
  { rowId: 201, tick: 12488, round: 2, payloadJson: '{"entityid":158,"x":166.31,"y":493.49,"z":0}' },
  { rowId: 202, tick: 12488, round: 2, payloadJson: '{"entityid":264,"x":-83,"y":99,"z":0}' },
];
const ANUBIS_FIRE_ENDS = [
  { rowId: 301, tick: 12938, round: 2, payloadJson: '{"entityid":158}' },
  { rowId: 302, tick: 12840, round: 2, payloadJson: '{"entityid":264}' },
];
const ANUBIS_FIRES_DOC = {
  fires: [
    { r: 2, e: 158, s: [[12488, 0, 166.31, 493.49, 0, 1]], o: 12900 }, // fixture flame-out
    { r: 2, e: 264, s: [[12488, 0, -83, 99, 0, 1]], o: 12840 },
  ],
};

test('two fires on one round+tick: each typed row takes its own entity, end and flame-out, in any start order', async () => {
  const startOrders = [ANUBIS_FIRE_STARTS, [...ANUBIS_FIRE_STARTS].reverse()];
  const endOrders = [ANUBIS_FIRE_ENDS, [...ANUBIS_FIRE_ENDS].reverse()];
  for (const starts of startOrders) {
    for (const ends of endOrders) {
      stubFires(ANUBIS_FIRES_DOC);
      try {
        const world = await loadSlot(ANUBIS_FIRE_ROWS, { inferno_startburn: starts, inferno_expire: ends });
        const a = rowsById(world).get(101);
        const b = rowsById(world).get(102);
        assert.equal(a.fireEntity, 158, 'the (166.31, 493.49) fire is entity 158');
        assert.equal(a.areaEndTick, 12938, 'its own expire, not the other fire’s');
        assert.equal(a.fireOutTick, 12900, 'its own flame-out');
        assert.equal(b.fireEntity, 264, 'the (-83, 99) fire is entity 264');
        assert.equal(b.areaEndTick, 12840, 'its own early expire');
        assert.equal(b.fireOutTick, 12840, 'its own flame-out');
      } finally {
        globalThis.fetch = realFetch;
      }
    }
  }
});

test('two smokes on one round+tick: each typed row takes its own entity and end, in any start order', async () => {
  const rows = [
    { id: 111, seq: 1, tick: 3000, round: 2, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: 500, posY: 500 },
    { id: 112, seq: 2, tick: 3000, round: 2, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: -300, posY: 200 },
  ];
  const starts = [
    { rowId: 211, tick: 3000, round: 2, payloadJson: '{"entityid":7,"x":500,"y":500,"z":0}' },
    { rowId: 212, tick: 3000, round: 2, payloadJson: '{"entityid":9,"x":-300,"y":200,"z":0}' },
  ];
  const ends = [
    { rowId: 311, tick: 4500, round: 2, payloadJson: '{"entityid":7}' },
    { rowId: 312, tick: 4200, round: 2, payloadJson: '{"entityid":9}' },
  ];
  for (const s of [starts, [...starts].reverse()]) {
    const world = await loadSlot(rows, { smokegrenade_detonate: s, smokegrenade_expired: ends });
    const byId = rowsById(world);
    assert.equal(byId.get(111).smokeEntity, 7, 'the (500, 500) smoke is entity 7');
    assert.equal(byId.get(111).areaEndTick, 4500, 'its own expire');
    assert.equal(byId.get(112).smokeEntity, 9, 'the (-300, 200) smoke is entity 9');
    assert.equal(byId.get(112).areaEndTick, 4200, 'its own expire');
  }
});

test('a single start in the slot stamps with NO positions (today’s behavior)', async () => {
  const rows = [
    { id: 121, seq: 1, tick: 3000, round: 2, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: 1, posY: 1 },
  ];
  const world = await loadSlot(rows, {
    smokegrenade_detonate: [{ rowId: 221, tick: 3000, round: 2, payloadJson: '{"entityid":7}' }],
    smokegrenade_expired: [{ rowId: 321, tick: 4500, round: 2, payloadJson: '{"entityid":7}' }],
  });
  const row = rowsById(world).get(121);
  assert.equal(row.smokeEntity, 7, 'one start → its entity, whatever its position');
  assert.equal(row.areaEndTick, 4500, 'and its end');
});

test('ambiguous slot with NO candidate positions: no stamp (unknown is never guessed)', async () => {
  const rows = [
    { id: 131, seq: 1, tick: 3000, round: 2, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: 500, posY: 500 },
  ];
  const world = await loadSlot(rows, {
    smokegrenade_detonate: [
      { rowId: 231, tick: 3000, round: 2, payloadJson: '{"entityid":7}' },
      { rowId: 232, tick: 3000, round: 2, payloadJson: '{"entityid":9}' },
    ],
    smokegrenade_expired: [
      { rowId: 331, tick: 4500, round: 2, payloadJson: '{"entityid":7}' },
      { rowId: 332, tick: 4200, round: 2, payloadJson: '{"entityid":9}' },
    ],
  });
  const row = rowsById(world).get(131);
  assert.equal('smokeEntity' in row, false, 'no position → no entity');
  assert.equal('areaEndTick' in row, false, 'no position → no end');
});

test('ambiguous slot with NO row position: no stamp', async () => {
  const rows = [
    { id: 141, seq: 1, tick: 3000, round: 2, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade' },
  ];
  const world = await loadSlot(rows, {
    smokegrenade_detonate: [
      { rowId: 241, tick: 3000, round: 2, payloadJson: '{"entityid":7,"x":500,"y":500}' },
      { rowId: 242, tick: 3000, round: 2, payloadJson: '{"entityid":9,"x":-300,"y":200}' },
    ],
    smokegrenade_expired: [{ rowId: 341, tick: 4500, round: 2, payloadJson: '{"entityid":7}' }],
  });
  const row = rowsById(world).get(141);
  assert.equal('smokeEntity' in row, false, 'the typed row has no x/y → unknown');
  assert.equal('areaEndTick' in row, false);
});

test('ambiguous slot with an EXACT distance tie: no stamp', async () => {
  const rows = [
    { id: 151, seq: 1, tick: 3000, round: 2, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: 0, posY: 50 },
  ];
  const world = await loadSlot(rows, {
    smokegrenade_detonate: [
      { rowId: 251, tick: 3000, round: 2, payloadJson: '{"entityid":7,"x":0,"y":0}' },
      { rowId: 252, tick: 3000, round: 2, payloadJson: '{"entityid":9,"x":0,"y":100}' },
    ],
    smokegrenade_expired: [
      { rowId: 351, tick: 4500, round: 2, payloadJson: '{"entityid":7}' },
      { rowId: 352, tick: 4200, round: 2, payloadJson: '{"entityid":9}' },
    ],
  });
  const row = rowsById(world).get(151);
  assert.equal('smokeEntity' in row, false, 'equidistant → unknown, never a coin flip');
  assert.equal('areaEndTick' in row, false);
});
