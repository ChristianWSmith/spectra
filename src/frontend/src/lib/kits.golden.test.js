// Golden equivalence for the defuse-kit lookup: the lookup over the producer's
// analysis-stream kits block (the Go rule, internal/analytics/defusekits.go)
// reproduces the OLD frontend rule's outputs recorded on two golden matches.
// The fixtures live in internal/integration/testdata/kits (the Go side pins the
// producer against the same expectations: TestGoldenKitEvidenceReproducesOldRule).
// Run: node --test src/lib/kits.golden.test.js   (from frontend/).
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

import { buildKitEvidence } from './replay/kits.js';

const dir = join(dirname(fileURLToPath(import.meta.url)), '../../../internal/integration/testdata/kits');
const fixtures = readdirSync(dir)
  .filter((f) => f.endsWith('.json'))
  .map((f) => JSON.parse(readFileSync(join(dir, f), 'utf8')));

test('fixtures cover two golden matches', () => {
  assert.equal(fixtures.length, 2);
});

for (const fx of fixtures) {
  test(`${fx.map}: the lookup over the producer stream reproduces the old rule`, () => {
    const ev = buildKitEvidence([], { holds: fx.stream.holds, windows: fx.stream.windows });
    assert.ok(ev, 'the stream block answers');
    for (const [sid, want] of Object.entries(fx.expect.held)) {
      let got = '';
      for (const tick of fx.expect.ticks) got += ev.hasKitAt(sid, tick) === true ? '1' : '0';
      assert.equal(got, want, `held state for ${sid}`);
    }
    const rows = fx.expect.windows.map(([id]) => ({ id, kind: 'weapon_drop' }));
    const lookup = buildKitEvidence(rows, { holds: fx.stream.holds, windows: fx.stream.windows });
    assert.equal(lookup.drops.size, fx.expect.windows.length, 'one window per drawable kit drop');
    for (const [id, from, to] of fx.expect.windows) {
      const row = rows.find((r) => r.id === id);
      assert.deepEqual(lookup.drops.get(row), { from, to: to === null ? Infinity : to }, `window of drop ${id}`);
    }
  });
}
