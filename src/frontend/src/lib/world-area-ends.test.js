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
//   · the WHOLE stream: the area reads take every generic row of the
//     generic.json document (no store page, whose default 500 truncated
//     a name the dev pool measured up to 774 rows in one match);
//   · fail-soft: a rejected generic.json read stamps nothing and never
//     fails the load (every area pair rides that one document).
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
const { forgetEventStreams } = await import('./replay/eventstream.js');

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
  bindings.handlers.GetEvent = () => null;
  bindings.handlers.GetEventDetails = () => [];
  forgetEventStreams();
  for (const k of Object.keys(sidecarDocs)) delete sidecarDocs[k];
  sidecarDocs['/generic'] = toStreamDoc(GENERIC);
  sidecarDocs['/rows'] = toRowsDoc(ROWS);
  installSidecarFetch();
}

// The sidecar documents the world reads over HTTP (lib/replay/eventstream.js
// and world.js loadFireCells), keyed by URL suffix. An Error value makes the
// fetch reject; an absent key answers 404 (a match without the stream).
const sidecarDocs = {};
function installSidecarFetch() {
  globalThis.fetch = async (url) => {
    const u = String(url);
    for (const [suffix, doc] of Object.entries(sidecarDocs)) {
      if (!u.endsWith(suffix)) continue;
      if (doc instanceof Error) throw doc;
      return { ok: true, json: async () => doc };
    }
    return { ok: false, status: 404 };
  };
}

// toRowsDoc writes the rows.json document (the columnar layout rows.go documents)
// for the typed rows: seq, tick, round, kind, attacker, victim, weapon, the
// positions and the grenade entity. Only the columns the world reads are set.
function toRowsDoc(rows) {
  const s = [];
  const idx = (v) => {
    const str = v == null ? '' : String(v);
    let i = s.indexOf(str);
    if (i < 0) {
      s.push(str);
      i = s.length - 1;
    }
    return i;
  };
  const out = rows.map((r) => {
    const a = new Array(23).fill(null);
    a[0] = r.seq;
    a[1] = r.tick;
    a[2] = r.round;
    a[3] = idx(r.kind);
    a[4] = idx(r.attacker);
    a[5] = idx('');
    a[6] = idx(r.victim);
    a[7] = idx('');
    a[8] = idx('');
    a[9] = idx('');
    a[10] = idx(r.weapon);
    a[11] = 0;
    a[12] = 0;
    a[13] = idx('');
    a[14] = 0;
    a[15] = idx('');
    a[16] = r.posX ?? null;
    a[17] = r.posY ?? null;
    return a;
  });
  return { s, rows: out };
}

// toStreamDoc writes the generic.json document the import would write for
// named rows: [tick, round, nameIdx, entityId, x, y], with the pairing
// entityid and the detonation pair read from the payload (null when absent).
function toStreamDoc(byName) {
  const names = Object.keys(byName);
  const rows = [];
  names.forEach((name, ni) => {
    for (const r of byName[name]) {
      const p = JSON.parse(r.payloadJson);
      const entity = Number.isFinite(p.entityid) ? p.entityid : null;
      const pos = Number.isFinite(p.x) && Number.isFinite(p.y) ? [p.x, p.y] : [null, null];
      rows.push([r.tick, r.round, ni, entity, ...pos]);
    }
  });
  return { names, rows };
}

function load() {
  return loadWorld({ matchId: 7, players: [], stateIndex: null, ticks: null, tickRate: 64 });
}

// The world rows are keyed by events.seq now (the stream carries no global
// id); the fixtures use seq == id, so the assertions keep their row numbers.
function rowsById(world) {
  return new Map(world.rows.map((r) => [r.seq, r]));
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

test('the area reads take EVERY row of the generic stream (no store page truncates a name)', async () => {
  // 780 starts of one name in one round: the store's default page (500) would
  // cut the last one off; the stream is read whole, so its pair still stamps.
  const N = 780;
  const det = Array.from({ length: N }, (_, i) => ({
    rowId: 1000 + i,
    tick: 10000 + i * 10,
    round: 1,
    payloadJson: `{"entityid":${1000 + i}}`,
  }));
  const endTick = 10000 + (N - 1) * 10 + 50;
  const exp = [{ rowId: 5000, tick: endTick, round: 1, payloadJson: `{"entityid":${1000 + N - 1}}` }];
  const rows = [
    { id: 900, seq: 900, tick: 10000 + (N - 1) * 10, round: 1, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: 0, posY: 0 },
  ];
  const world = await loadSlot(rows, { smokegrenade_detonate: det, smokegrenade_expired: exp });
  assert.equal(rowsById(world).get(900).areaEndTick, endTick, 'the last of 780 starts pairs with its expire');
});

test('a rejected generic.json read fails soft: no area stamp at all, the load still resolves', async () => {
  scriptWorld();
  sidecarDocs['/generic'] = new Error('read failed');
  installSidecarFetch();
  const world = await load();
  const byId = rowsById(world);
  assert.equal(world.rows.length, ROWS.length, 'a failed side channel never fails the load');
  assert.equal('areaEndTick' in byId.get(1), false, 'the smoke stays unstamped (fallback lifetime applies)');
  assert.equal('areaEndTick' in byId.get(4), false, '…for every smoke in that pair');
  assert.equal('areaEndTick' in byId.get(2), false, 'the fire pair too: every pair rides the one generic document');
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
  sidecarDocs['/fires'] = doc;
  installSidecarFetch();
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
  scriptWorld(); // the fires route answers 404 (no channel)
  const world = await load();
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
function loadSlot(rows, generic, fires = null) {
  scriptWorld();
  if (fires) sidecarDocs['/fires'] = fires;
  sidecarDocs['/rows'] = toRowsDoc(rows);
  installSidecarFetch();
  bindings.handlers.GetEvents = () => rows.map((r) => ({ ...r }));
  sidecarDocs['/generic'] = toStreamDoc(generic);
  installSidecarFetch();
  return load();
}

const ANUBIS_FIRE_ROWS = [
  { id: 101, seq: 101, tick: 12488, round: 2, kind: 'grenade', attacker: '1', weapon: 'Molotov', posX: 166.31, posY: 493.49 },
  { id: 102, seq: 102, tick: 12488, round: 2, kind: 'grenade', attacker: '1', weapon: 'Molotov', posX: -83, posY: 99 },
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
      try {
        const world = await loadSlot(ANUBIS_FIRE_ROWS, { inferno_startburn: starts, inferno_expire: ends }, ANUBIS_FIRES_DOC);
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
    { id: 111, seq: 111, tick: 3000, round: 2, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: 500, posY: 500 },
    { id: 112, seq: 112, tick: 3000, round: 2, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: -300, posY: 200 },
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
    { id: 121, seq: 121, tick: 3000, round: 2, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: 1, posY: 1 },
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
    { id: 131, seq: 131, tick: 3000, round: 2, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: 500, posY: 500 },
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
    { id: 141, seq: 141, tick: 3000, round: 2, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade' },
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
    { id: 151, seq: 151, tick: 3000, round: 2, kind: 'grenade', attacker: '1', weapon: 'Smoke Grenade', posX: 0, posY: 50 },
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
