// The frontend filter language over the replay rows. The fixture
// (test/fixtures/replay-feed-filter.json) is a FROZEN pin: it carries the
// rows.json stream and the seqs for a fixed filter matrix, generated from the
// store's SQL matcher (the EventFilter clauses, via the Go test
// TestGoldenReplayFeedFilterFixture) before that matcher was removed. The
// frontend now filters the rows itself and no production code sends these
// filter fields to the store any more (MatchService.GetEvents was removed with
// the sidecar feed), so there is no live oracle to regenerate from; the Go
// generator was deleted and this fixture is kept byte for byte as the record of
// the matrix's expected answers. Run: node --test src/lib/replay/rowfilter.test.js
// (from frontend/).
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { filterEventRows, RowFilterUnsupported, ROW_KINDS, ANALYSIS_KINDS } from './rowfilter.js';
import { expandRows } from './eventstream.js';

const fixture = JSON.parse(
  readFileSync(fileURLToPath(new URL('../../../test/fixtures/replay-feed-filter.json', import.meta.url)), 'utf8'),
);

test('the kind lists mirror the Go lists', () => {
  assert.deepEqual(ROW_KINDS, fixture.rowKinds);
  assert.deepEqual(ANALYSIS_KINDS, fixture.analysisKinds);
});

for (const match of fixture.matches) {
  // The feed's row stream: rows.json merged with the analysis rows, in seq order.
  const rows = [...expandRows(match.rows), ...expandRows(match.analysisRows)].sort((a, b) => a.seq - b.seq);
  for (const c of match.cases) {
    test(`${match.name} ${c.name} matches the store`, () => {
      const got = filterEventRows(rows, c.filter, { offset: c.offset, limit: c.limit, facts: match.facts }).map((r) => r.seq);
      assert.deepEqual(got, c.seqs);
      for (let i = 1; i < got.length; i++) assert.ok(got[i] > got[i - 1], 'store order: seq ascending');
    });
  }
}

test('side and team without facts are refused, not guessed', () => {
  const rows = expandRows(fixture.matches[0].rows);
  assert.throws(() => filterEventRows(rows, { side: 'ct' }), RowFilterUnsupported);
  assert.throws(() => filterEventRows(rows, { team: 'ct' }), RowFilterUnsupported);
  assert.throws(() => filterEventRows(rows, { kinds: ['chat'] }), RowFilterUnsupported);
});

// The team clause reads the analysis stream's teams rows: a pending analysis (teams
// null) refuses it, even with the meta facts present; the side clause still answers.
test('a team filter while the analysis is pending is refused, not guessed', () => {
  const match = fixture.matches[0];
  const rows = [...expandRows(match.rows), ...expandRows(match.analysisRows)].sort((a, b) => a.seq - b.seq);
  assert.throws(() => filterEventRows(rows, { team: 'ct' }, { facts: { ...match.facts, teams: null } }), RowFilterUnsupported);
  assert.doesNotThrow(() => filterEventRows(rows, { side: 'ct' }, { facts: { ...match.facts, teams: null } }));
});


test('the matrix covers non-empty and empty answers', () => {
  const all = fixture.matches.flatMap((m) => m.cases.filter((c) => c.seqs));
  assert.ok(all.some((c) => c.seqs.length > 0));
  assert.ok(all.some((c) => c.seqs.length === 0));
});

// A bbox with loops (a zone's shape) keeps only the rows whose endpoint lies inside the
// shape, not merely inside its bounds: the L-shaped notch of the bounding box is out.
test('a bbox carrying loops keeps only rows inside the shape', async () => {
  const { filterEventRows } = await import('./rowfilter.js');
  const loops = [[[0, 0], [100, 0], [100, 20], [20, 20], [20, 100], [0, 100]]];
  const bbox = { minX: 0, minY: 0, maxX: 100, maxY: 100, loops };
  const row = (x, y) => ({ kind: 'kill', round: 1, tick: 1, seq: 1, posX: x, posY: y, attacker: '1', victim: '2' });
  const rows = [row(10, 10), row(80, 80), row(50, 10)];
  const out = filterEventRows(rows, { roundFrom: 0, roundTo: 0, cats: [], bbox }, { limit: 10 });
  assert.deepEqual(out.map((r) => [r.posX, r.posY]), [[10, 10], [50, 10]]);
});
