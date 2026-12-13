// The frontend filter language over the replay rows, golden-tested against the
// store's matcher: the fixture (test/fixtures/replay-feed-filter.json) carries the
// rows.json stream and the SQL oracle's seqs for a fixed filter matrix (written by
// internal/integration TestGoldenReplayFeedFilterFixture). Run:
// node --test src/lib/replay/rowfilter.test.js (from frontend/).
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

test('the matrix covers non-empty and empty answers', () => {
  const all = fixture.matches.flatMap((m) => m.cases.filter((c) => c.seqs));
  assert.ok(all.some((c) => c.seqs.length > 0));
  assert.ok(all.some((c) => c.seqs.length === 0));
});
