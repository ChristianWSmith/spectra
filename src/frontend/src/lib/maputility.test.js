// maputility.test.js — the map utility log's pure helpers: the page's order and keyset, the
// batch reads' id lists, and the per-match split. The keyset is run against a real SQLite
// table (node:sqlite) with the matches columns it reads, so the order and the cursor are
// checked as SQL, not as strings.
import test from 'node:test';
import assert from 'node:assert/strict';
import { DatabaseSync } from 'node:sqlite';
import {
  MAP_PAGE_SIZE,
  validMapId,
  matchPageSql,
  pageOf,
  matchOf,
  withIds,
  idList,
  splitByMatch,
  openRoundsOf,
  openKeyOf,
} from './builtins/map/maputility.js';

// A library of ready matches on one map, with the stored columns the page reads. Each row: id,
// patch_version, extracted_at, imported_at. The expected newest-first order is written out by hand.
const FIXTURE = [
  [1, 0, '2026-01-05 10:00', '2026-01-05 10:00'],
  [2, 0, null, '2026-02-01 09:00'], // never extracted: its import time stands in
  [3, 11402, '2026-03-01 08:00', '2026-03-01 08:00'], // patched: first
  [4, 11402, '2026-03-02 08:00', '2026-03-02 08:00'], // same patch, later
  [5, 11500, '2026-02-20 08:00', '2026-02-20 08:00'], // a higher patch than 4 is newer
  [6, 0, '2026-01-05 10:00', '2026-01-05 10:00'], // same time as 1: the higher id first
  [7, 0, '2026-04-01 08:00', '2026-04-01 08:00'],
];
const EXPECTED = [5, 4, 3, 7, 2, 6, 1];

function db() {
  const d = new DatabaseSync(':memory:');
  d.exec(
    'CREATE TABLE matches (id INTEGER PRIMARY KEY, map TEXT, status TEXT, tick_rate REAL, side_switches INTEGER,' +
      ' score_ct INTEGER, score_t INTEGER, patch_version INTEGER, extracted_at TEXT, imported_at TEXT)',
  );
  const ins = d.prepare('INSERT INTO matches VALUES (?, ?, ?, 64, 1, 13, 7, ?, ?, ?)');
  for (const [id, patch, ext, imp] of FIXTURE) ins.run(id, 'de_mirage', 'ready', patch, ext, imp);
  // Other maps and states never list on this page.
  ins.run(90, 'de_dust2', 'ready', 0, '2026-05-01', '2026-05-01');
  d.prepare('INSERT INTO matches VALUES (91, ?, ?, 64, 1, 0, 0, 0, NULL, NULL)').run('de_mirage', 'queued');
  return d;
}

function allPages(d, size = MAP_PAGE_SIZE) {
  const ids = [];
  let after = null;
  for (let guard = 0; guard < 50; guard++) {
    const rows = d.prepare(matchPageSql('de_mirage', after)).all();
    const { items, more } = pageOf(rows.map((r) => Object.values(r)), size);
    ids.push(...items.map((r) => Number(r[0])));
    if (!more) break;
    after = ids.at(-1);
  }
  return ids;
}

test('map ids are the official defuse names only', () => {
  assert.equal(validMapId('de_mirage'), 'de_mirage');
  assert.equal(validMapId('de_dust2'), 'de_dust2');
  assert.equal(validMapId('cs_office'), null);
  assert.equal(validMapId('de_mirage; DROP TABLE matches'), null);
  assert.equal(validMapId("de_x' OR '1'='1"), null);
  assert.equal(validMapId(null), null);
});

test('matchPageSql refuses a non-official map and a bad cursor', () => {
  assert.throws(() => matchPageSql('cs_office'));
  assert.throws(() => matchPageSql('de_mirage', 'x; --'));
  assert.throws(() => matchPageSql('de_mirage', 0));
});

test('the first page is the newest-first order: patched by patch, then time, then id', () => {
  const d = db();
  const first = d.prepare(matchPageSql('de_mirage')).all().map((r) => r.id);
  assert.deepEqual(first, EXPECTED);
});

test('keyset paging walks every ready match of the map once, in the same order', () => {
  const d = db();
  assert.deepEqual(allPages(d, 2), EXPECTED);
  assert.deepEqual(allPages(d, 3), EXPECTED);
  assert.deepEqual(allPages(d, 100), EXPECTED);
});

test('pageOf keeps a page and reports a next page only when a row lies past it', () => {
  const rows = [[1], [2], [3]];
  assert.deepEqual(pageOf(rows, 2), { items: [[1], [2]], more: true });
  assert.deepEqual(pageOf(rows, 3), { items: rows, more: false });
  assert.deepEqual(pageOf([], 3), { items: [], more: false });
});

test('matchOf reads a page row, with the date the match entered the library', () => {
  const h = matchOf([3, 64, 1, 13, 7, 11402, '2026-03-01 08:00']);
  assert.deepEqual(h, { id: 3, tickRate: 64, sideSwitches: 1, scoreCt: 13, scoreT: 7, patchVersion: 11402, when: '2026-03-01 08:00' });
  assert.equal(matchOf([4, 0, 0, 0, 0, 0, '']).when, '');
});

test('batch id lists are integers only and fill the {IDS} of a batch read', () => {
  assert.equal(idList([3, 4]), '(3,4)');
  assert.throws(() => idList([3, '4); DROP TABLE events;--']));
  assert.equal(withIds('SELECT 1 FROM t WHERE match_id IN {IDS}', [7]), 'SELECT 1 FROM t WHERE match_id IN (7)');
});

test('splitByMatch groups rows per match and drops the leading match id', () => {
  const m = splitByMatch([
    [3, 'a', 1],
    [4, 'b', 2],
    [3, 'c', 3],
  ]);
  assert.deepEqual(m.get(3), [
    ['a', 1],
    ['c', 3],
  ]);
  assert.deepEqual(m.get(4), [['b', 2]]);
  assert.equal(m.get(9), undefined);
});

test('expanded rounds are kept per match, so round 3 of one match does not open another', () => {
  const keys = [openKeyOf(3, 2), openKeyOf(4, 5)];
  assert.deepEqual(openRoundsOf(keys, 3), [2]);
  assert.deepEqual(openRoundsOf(keys, 4), [5]);
  assert.deepEqual(openRoundsOf(keys, 9), []);
});
