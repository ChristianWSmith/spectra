// Shared zone resolver vectors (internal/models/testdata/zone_vectors.json). The Go ZoneAt
// reads the same fixture (internal/models/zone_test.go); this test checks the JS zoneAt agrees.
// Only sets marked shared=true apply: the JS resolver has no height-bounds rule.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { zoneAt } from './zonefootprint.js';

const fixture = JSON.parse(
  readFileSync(fileURLToPath(new URL('../../../../internal/models/testdata/zone_vectors.json', import.meta.url)), 'utf8'),
);

// toPlace maps a fixture zone (the Go ZoneSet shape) onto the meta.places entry zoneAt reads.
const toPlace = (z) => ({ name: z.name, label: z.label, footprint: z.polygon, planes: z.planes, centroid: z.centroid });

for (const set of fixture.sets.filter((s) => s.shared)) {
  test(`zoneAt agrees with the shared vectors: ${set.name}`, () => {
    const meta = { places: set.zones.map(toPlace) };
    for (const v of set.vectors) {
      assert.equal(zoneAt(meta, v.x, v.y, v.z), v.label, `(${v.x}, ${v.y}, ${v.z})`);
    }
  });
}
