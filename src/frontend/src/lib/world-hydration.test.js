// The world's typed anchor (lib/replay/world.js loadWorldBody, driven through
// the public loadWorld): the rows come from the rows.json stream keyed by
// events.seq, the grenade entities ride the stream rows (no detail read), and
// the analysis overlay (analysisoverlay.js) adds the kill-credit flags and the
// death-drop rows. Pins:
//   · the stream entities land on the rows by seq, and an entity-less row
//     carries NO `entity` key (unknown is absent, never a stamped 0);
//   · no grenade detail read runs (GetEventDetails is called only for drops);
//   · each death drop follows its kill's seq and takes its payload by id;
//   · a missing stream is an empty anchor, and a failed drop read leaves its
//     drops without a payload (fail-soft).
//
// Run: node --test src/lib/world-hydration.test.js (from frontend/; the
// lib test glob src/lib/*.test.js picks it up too).
import test from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { installEsmDirHook } from '../../test/esm-dir-hook.mjs';

installEsmDirHook();

// world.js → services.js → the generated bindings: redirect them to the test
// stubs before the module graph loads (hooks are per-process; this file runs
// alone).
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
const { forgetAnalysisStream } = await import('./replay/analysisstream.js');

// The rows stream (rows.json): one row per seq, grenade entity in the entity
// column. The fixture mirrors what the import writes for these rows.
const STREAM_ROWS = [
  { seq: 0, tick: 100, round: 1, kind: 'grenade_throw', attacker: '100', weapon: 'smokegrenade', entity: 4242 },
  { seq: 1, tick: 110, round: 1, kind: 'grenade_bounce', attacker: '100', weapon: 'smokegrenade', entity: 4242 },
  { seq: 2, tick: 120, round: 1, kind: 'grenade_bounce', attacker: '100', weapon: 'hegrenade', entity: 777 },
  { seq: 3, tick: 130, round: 1, kind: 'grenade', attacker: '100', weapon: 'smokegrenade' },
  { seq: 4, tick: 140, round: 1, kind: 'grenade', attacker: '100', weapon: 'hegrenade' },
  { seq: 5, tick: 150, round: 1, kind: 'grenade', attacker: '100', weapon: 'molotov' },
  { seq: 6, tick: 160, round: 1, kind: 'grenade', attacker: '100', weapon: 'incgrenade' },
  { seq: 7, tick: 170, round: 1, kind: 'kill', attacker: '100', victim: '200', weapon: 'ak47' },
  { seq: 8, tick: 180, round: 1, kind: 'grenade_throw', attacker: '100', weapon: 'flashbang' },
];

// toRowsDoc writes rows.json's columnar form for the fixture rows (the layout
// internal/sidecar/rows.go documents; string columns dictionary-coded).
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
    a[5] = idx(r.attackerName);
    a[6] = idx(r.victim);
    a[7] = idx(r.victimName);
    a[8] = idx(r.assister);
    a[9] = idx(r.assisterName);
    a[10] = idx(r.weapon);
    a[11] = 0;
    a[12] = 0;
    a[13] = idx('');
    a[14] = 0;
    a[15] = idx('');
    a[22] = r.entity ?? null;
    return a;
  });
  return { s, rows: out };
}

// sidecarDocs answers the HTTP documents the world reads (rows, generic, fires,
// …) by URL suffix; an Error rejects, an absent key is a 404.
const sidecarDocs = {};
function installFetch() {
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

// scriptWorld resets the bindings stub and the sidecar documents, then answers
// the rows stream and the analysis stream: current (meta says so, with the
// analysis document) or pending (meta says pending, no analysis document).
function scriptWorld({ analysis = null, rows = STREAM_ROWS } = {}) {
  bindings.resetCalls();
  forgetEventStreams();
  forgetAnalysisStream();
  for (const k of Object.keys(sidecarDocs)) delete sidecarDocs[k];
  sidecarDocs['/rows'] = toRowsDoc(rows);
  sidecarDocs['/generic'] = { names: [], rows: [] };
  if (analysis) {
    sidecarDocs['/meta'] = { analysis: { state: 'current', fingerprint: 'fp' } };
    sidecarDocs['/analysis'] = analysis;
  } else {
    sidecarDocs['/meta'] = { analysis: { state: 'pending' } };
  }
  installFetch();
  bindings.handlers.GetEvents = () => [];
  bindings.handlers.GetGenericEvents = () => [];
  bindings.handlers.GetEvent = () => null;
  bindings.handlers.GetEventDetails = () => [];
}

// The kill row the analysis tests join credit onto (seq 7, its drop shares the seq).
const KILL_ROW = { seq: 7, tick: 170, round: 1, kind: 'kill', attacker: '100', victim: '200', weapon: 'ak47' };

function load() {
  return loadWorld({ matchId: 7, players: [], stateIndex: null, ticks: null, tickRate: 64 });
}

test('the stream entities land on the rows by seq; an entity-less row keeps NO entity key', async () => {
  scriptWorld();
  const world = await load();
  assert.equal(world.rows.length, STREAM_ROWS.length, 'every stream row survives normalization');
  const bySeq = new Map(world.rows.map((r) => [r.seq, r]));
  assert.equal(bySeq.get(0).entity, 4242, 'the throw takes its projectile entity');
  assert.equal(bySeq.get(1).entity, 4242, 'a bounce of the SAME projectile takes it too');
  assert.equal(bySeq.get(2).entity, 777, 'a second projectile');
  for (const seq of [3, 4, 5, 6, 7, 8]) {
    assert.equal('entity' in bySeq.get(seq), false, `seq ${seq} must stay entity-less`);
  }
});

test('no grenade detail read runs: the entities ride the stream, GetEventDetails is for drops only', async () => {
  scriptWorld();
  await load();
  assert.equal(bindings.callCount('GetEventDetails'), 0, 'no drop rows → no detail read at all');
  assert.equal(bindings.callCount('GetEvent'), 0, 'no per-row detail read either');
});

test('the analysis stream joins kill credit by seq; a death drop follows its kill and carries its payload', async () => {
  scriptWorld({
    rows: [...STREAM_ROWS, KILL_ROW],
    analysis: {
      fingerprint: 'fp',
      kills: [[7, true, false, true, false, '', true, false, false]],
      drops: [[7, 1, -5, 170, 1, '200', '', 'ak47', false, null, null, null, 'gun', 30, 90]],
      windows: [],
      floors: null,
    },
  });
  const world = await load();
  const kill = world.rows.find((r) => r.kind === 'kill');
  assert.equal(kill.countsAsKill, true, 'kill credit comes from the analysis stream');
  assert.equal(kill.throughSmoke, true, 'the kill-row flag comes from the analysis stream');
  const drop = world.rows.find((r) => r.kind === 'weapon_drop');
  assert.ok(drop, 'the drop row loads');
  assert.ok(world.rows.indexOf(drop) > world.rows.indexOf(kill), 'the drop sorts after its kill (same seq)');
  assert.equal(drop.dropCat, 'gun');
  assert.deepEqual(drop.dropAmmo, { mag: 30, reserve: 90 });
});

test('a pending analysis stream gives kill rows no credit and no drops (honest, never a guess)', async () => {
  scriptWorld({ rows: [...STREAM_ROWS, KILL_ROW], analysis: null });
  const world = await load();
  const kill = world.rows.find((r) => r.kind === 'kill');
  assert.ok(kill, 'the import kill row still loads');
  assert.equal(kill.countsAsKill, null, 'no credit while pending');
  assert.equal(world.rows.some((r) => r.kind === 'weapon_drop'), false, 'no drops while pending');
});

test('a missing rows stream is an empty anchor, not a load error', async () => {
  scriptWorld();
  delete sidecarDocs['/rows'];
  const world = await load();
  assert.deepEqual(world.rows, [], 'no stream and no overlay rows → no rows');
});

