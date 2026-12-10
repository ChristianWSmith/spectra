// Shared zone resolver vectors (internal/models/testdata/zone_vectors.json). The Go ZoneAt
// reads the same fixture (internal/models/zone_test.go); this test checks the JS zoneAt agrees.
// Each set goes through the zone-set adapter (zoneset.js), the path a map's active set takes.
// Only sets marked shared=true apply.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { zoneAt } from './zonefootprint.js';
import { withActiveZones } from './zoneset.js';

const fixture = JSON.parse(
  readFileSync(fileURLToPath(new URL('../../../../internal/models/testdata/zone_vectors.json', import.meta.url)), 'utf8'),
);

for (const set of fixture.sets.filter((s) => s.shared)) {
  test(`zoneAt agrees with the shared vectors: ${set.name}`, () => {
    const meta = withActiveZones(null, { zones: set.zones });
    for (const v of set.vectors) {
      assert.equal(zoneAt(meta, v.x, v.y, v.z), v.label, `(${v.x}, ${v.y}, ${v.z})`);
    }
  });
}
