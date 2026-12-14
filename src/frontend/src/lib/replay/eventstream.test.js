// The replay event readers: columnar documents expand to row objects, generic
// rows page like the store read, each document is fetched once per session, and
// an absent document is reported. Run: node --test src/lib/replay/eventstream.test.js
// (from frontend/).
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  forgetEventStreams,
  loadSoundStream,
  loadGenericStream,
  loadEventStream,
  loadRowsStream,
  loadMetaDocument,
  loadDetailsStream,
  genericRowsOf,
  soundPresenceOf,
  blindDurationsOf,
  missingEventStreams,
} from './eventstream.js';

// Stub the asset server: each route answers from a fixture, and every fetch is counted.
function stubFetch(routes) {
  const calls = [];
  globalThis.fetch = async (url) => {
    calls.push(url);
    const name = String(url).split('/').pop();
    if (!(name in routes)) return { ok: false, status: 404, json: async () => null };
    return { ok: true, status: 200, json: async () => JSON.parse(JSON.stringify(routes[name])) };
  };
  return calls;
}

const sounds = {
  steamIds: ['1', '2'],
  kinds: ['step', 'land'],
  materials: ['concrete', ''],
  teams: ['ct', ''],
  rows: [
    [10, 1, 0, 0, 0, 0],
    [20, 1, 1, 1, 1, 1],
    [30, 2, 0, 0, 0, 0],
  ],
};
const generic = {
  names: ['buytime_ended', 'smokegrenade_detonate'],
  rows: [
    [10, 1, 0, null, null, null],
    [20, 1, 1, 5, 100, 200],
    [30, 2, 1, 6, 1, 2],
    [40, 2, 1, null, null, null],
  ],
};

test('sound rows expand from the columnar document, in tick order', async () => {
  forgetEventStreams();
  stubFetch({ 'sounds': sounds });
  const rows = await loadSoundStream(9);
  assert.equal(rows.length, 3);
  assert.deepEqual(rows[0], { tick: 10, round: 1, steamId: '1', kind: 'step', material: 'concrete', teamPrefix: 'ct' });
  assert.equal(rows[1].steamId, '2');
  assert.deepEqual(soundPresenceOf(rows, 9), { matchId: 9, total: 3, byKind: { step: 2, land: 1 } });
});

test('generic rows filter by name and round in stored order and page like the store', async () => {
  forgetEventStreams();
  stubFetch({ 'generic': generic });
  const rows = await loadGenericStream(9);
  assert.deepEqual(genericRowsOf(rows, 9, 'smokegrenade_detonate', 2, 0, 0).map((r) => r.tick), [30, 40]);
  assert.deepEqual(genericRowsOf(rows, 9, 'smokegrenade_detonate', -1, 1, 1).map((r) => r.tick), [30]);
  assert.equal(genericRowsOf(rows, 9, 'smokegrenade_detonate', -1, 0, 5).length, 0);
  assert.equal(genericRowsOf(rows, 9, '', -1, 0, 0)[0].matchId, 9);
  assert.equal(genericRowsOf(rows, 9, 'smokegrenade_detonate', -1, 0, 0)[0].entityId, 5);
});

test('each document is fetched once per session and shared by every reader', async () => {
  forgetEventStreams();
  const calls = stubFetch({ 'sounds': sounds, 'events': { chat: [], blinds: [{ seq: 4, ms: 1200 }] } });
  await loadSoundStream(9);
  await loadSoundStream(9);
  const doc = await loadEventStream(9);
  await loadEventStream(9);
  assert.equal(calls.filter((u) => u.endsWith('/sounds')).length, 1);
  assert.equal(calls.filter((u) => u.endsWith('/events')).length, 1);
  assert.deepEqual(blindDurationsOf(doc), [{ seq: 4, ms: 1200 }]);
});

test('forgetEventStreams drops the memo, so the next open fetches again', async () => {
  forgetEventStreams();
  const calls = stubFetch({ 'sounds': sounds });
  await loadSoundStream(9);
  forgetEventStreams();
  await loadSoundStream(9);
  assert.equal(calls.filter((u) => u.endsWith('/sounds')).length, 2);
});

test('an absent document resolves null and is reported as missing', async () => {
  forgetEventStreams();
  stubFetch({});
  assert.equal(await loadSoundStream(9), null);
  assert.equal(await loadGenericStream(9), null);
  assert.deepEqual(missingEventStreams().sort(), ['generic', 'sounds'].sort());
  assert.deepEqual(genericRowsOf(null, 9, 'buytime_ended', -1, 0, 0), []);
  assert.deepEqual(soundPresenceOf(null, 9), { matchId: 9, total: 0, byKind: {} });
});

// An unreadable body (torn or invalid JSON) resolves null AND counts as
// missing, like a 404: the memo keeps the null for the whole session, so
// without this the view would show an empty default instead of saying the data
// is unavailable. The sidecar writes temp+rename now (internal/sidecar), which
// shrinks the window; this keeps the report honest for a body that cannot be
// read anyway (a body that parses but is not a document reads the same way).
test('an unreadable document resolves null and is reported as missing', async () => {
  forgetEventStreams();
  globalThis.fetch = async () => ({
    ok: true,
    status: 200,
    json: async () => {
      throw new SyntaxError('unexpected end of JSON input');
    },
  });
  assert.equal(await loadEventStream(9), null);
  assert.deepEqual(missingEventStreams(), ['events']);

  forgetEventStreams();
  globalThis.fetch = async () => ({ ok: true, status: 200, json: async () => null });
  assert.equal(await loadEventStream(9), null);
  assert.deepEqual(missingEventStreams(), ['events']);
});

// expandRows: the rows.json columns become EventRow-shaped objects keyed by seq.
// Flags decode to booleans; positions and the entity exist only when present.
test('expandRows decodes the columns, the flag bits and the optional fields', async () => {
  const { expandRows } = await import('./eventstream.js');
  const doc = {
    s: ['kill', '7656', 'Ann', '7657', 'Bob', '', 'ak47', 'A'],
    rows: [
      [5, 900, 2, 0, 1, 2, 3, 4, 5, 5, 6, 1 | 16, 12.5, 5, 100, 7, 1.25, 2.5, null, null, null, null, null],
      [6, 910, 2, 0, 3, 5, 3, 5, 5, 5, 6, 0, 0, 5, 0, 5, null, null, null, null, null, null, 4242],
    ],
  };
  const [kill, plain] = expandRows(doc);
  assert.equal(kill.seq, 5);
  assert.equal(kill.kind, 'kill');
  assert.equal(kill.attacker, '7656');
  assert.equal(kill.attackerName, 'Ann');
  assert.equal(kill.weapon, 'ak47');
  assert.equal(kill.headshot, true, 'flag bit 1');
  assert.equal(kill.wallbang, false, 'flag bit 2 clear');
  assert.equal(kill.postMatch, true, 'flag bit 16');
  assert.equal(kill.posX, 1.25);
  assert.equal(kill.posY, 2.5);
  assert.equal('posZ' in kill, false, 'an absent position stays absent');
  assert.equal('entity' in kill, false, 'no entity on a kill');
  assert.equal(plain.entity, 4242, 'a grenade entity rides the row');
  assert.equal(plain.headshot, false);
});

// genericRowsOf mirrors store.GetGenericEvents paging: the default page is 500,
// and a limit above 5000 is clamped to 5000 (the same cap the store applies).
test('genericRowsOf reproduces the store page clamp (500 default, 5000 max)', () => {
  const rows = Array.from({ length: 6000 }, (_, i) => ({ tick: i, round: 1, name: 'buytime_ended', entityId: 0, x: 0, y: 0 }));
  assert.equal(genericRowsOf(rows, 9, 'buytime_ended', -1, 0, 0).length, 500);
  assert.equal(genericRowsOf(rows, 9, 'buytime_ended', -1, 9000, 0).length, 5000);
  assert.equal(genericRowsOf(rows, 9, 'buytime_ended', -1, 10, 5995).length, 5);
});

// The committed rows.json the Go encoder writes for its sample rows
// (internal/sidecar TestRowsFixtureMatchesEncoder pins the bytes). expandRows
// must read it back to exactly the rows the Go test encodes.
test('expandRows reads the committed rows.json fixture the Go encoder writes', async () => {
  const { expandRows } = await import('./eventstream.js');
  const doc = JSON.parse(readFileSync(new URL('./testdata/rows-sample.json', import.meta.url), 'utf8'));
  assert.deepEqual(expandRows(doc), [
    {
      seq: 1, tick: 10, round: 1, kind: 'kill',
      attacker: '76561198000000001', attackerName: 'a',
      victim: '76561198000000002', victimName: 'b',
      assister: '', assisterName: '', weapon: 'ak47',
      distance: 12.5, hitgroup: '', dmg: 100, site: 'A',
      headshot: true, wallbang: false, noscope: false, attackerInAir: null, postMatch: true,
      posX: 1.5, posY: -2.25, posZ: 0, attackerPosX: 1.5,
    },
    {
      seq: 2, tick: 20, round: 1, kind: 'grenade',
      attacker: '76561198000000001', attackerName: '',
      victim: '', victimName: '', assister: '', assisterName: '', weapon: 'Smoke Grenade',
      distance: 0, hitgroup: '', dmg: 0, site: '',
      headshot: false, wallbang: true, noscope: false, attackerInAir: true, postMatch: false,
      entity: 42,
    },
    {
      // The pickup row carries its stored cat (the only row with one):
      // the column is null everywhere else, so no other row gains it.
      seq: 3, tick: 30, round: 1, kind: 'weapon_pickup',
      attacker: '76561198000000002', attackerName: '',
      victim: '', victimName: '', assister: '', assisterName: '', weapon: 'AK-47',
      distance: 0, hitgroup: '', dmg: 0, site: '',
      headshot: false, wallbang: false, noscope: false, attackerInAir: null, postMatch: false,
      cat: 'gun',
    },
  ]);
});

// A live analysis rewrite (library.RewriteReplayRounds — rows/events today,
// sounds/generic beside them) replaces documents under an OPEN replay, and
// Replay's spectra:analysis-done refresh drops the whole session memo so the
// readers refetch. The drop is deliberately all-or-nothing: every document the
// producer may touch must read again, and the absence record goes with it (a
// document that turns up after a reprocess is no longer "missing").
test('forgetEventStreams drops every document the analysis rewrite may touch', async () => {
  forgetEventStreams();
  const calls = stubFetch({
    rows: { s: [], rows: [] },
    events: { chat: [], blinds: [] },
    sounds,
    generic,
    meta: { analysis: { state: 'current', fingerprint: 'a' } },
    details: { rows: [] },
  });
  const readAll = () =>
    Promise.all([
      loadRowsStream(9),
      loadEventStream(9),
      loadSoundStream(9),
      loadGenericStream(9),
      loadMetaDocument(9),
      loadDetailsStream(9),
    ]);
  await readAll();
  forgetEventStreams();
  await readAll();
  for (const name of ['rows', 'events', 'sounds', 'generic', 'meta', 'details']) {
    assert.equal(
      calls.filter((u) => u.endsWith(`/${name}`)).length,
      2,
      `${name} refetched once after the drop`,
    );
  }
  assert.deepEqual(missingEventStreams(), [], 'the absence record drops with the memos');
});
