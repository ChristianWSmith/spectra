// maps.test.js — the Maps pillar's shared helpers (maps.js): the raw-name to map id
// normalization that links and route names rely on.
// Run: node --test src/lib/maps.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { mapIdFromName, mapPath } from './maps.js';

test('mapIdFromName: a bare map name is its own id', () => {
  assert.equal(mapIdFromName('de_mirage'), 'de_mirage');
  assert.equal(mapIdFromName('  cs_office '), 'cs_office');
});

test('mapIdFromName: the workshop prefix is stripped', () => {
  assert.equal(mapIdFromName('workshop/3240880604/de_ancient'), 'de_ancient');
});

test('mapIdFromName: a name that is not a valid map id is null', () => {
  assert.equal(mapIdFromName(''), null);
  assert.equal(mapIdFromName(null), null);
  assert.equal(mapIdFromName('De_Mirage'), null);
  assert.equal(mapIdFromName('de mirage'), null);
  assert.equal(mapIdFromName('x'.repeat(65)), null);
});

test('mapPath: the page path of a map, or null', () => {
  assert.equal(mapPath('workshop/1/de_inferno'), '/map/de_inferno');
  assert.equal(mapPath('bad name'), null);
});
