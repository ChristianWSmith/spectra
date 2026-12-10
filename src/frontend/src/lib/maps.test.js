// maps.test.js — the Maps pillar's shared helpers (maps.js): the official map id
// a name stands for, and the links and route names built from it.
// Run: node --test src/lib/maps.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { mapIdFromName, mapPath } from './maps.js';

test('mapIdFromName: an official defuse map name is its own id', () => {
  assert.equal(mapIdFromName('de_mirage'), 'de_mirage');
  assert.equal(mapIdFromName('de_ancient'), 'de_ancient');
});

test('mapIdFromName: a workshop copy is not a map (no stripping)', () => {
  assert.equal(mapIdFromName('workshop/3240880604/de_ancient'), null);
});

test('mapIdFromName: a non-defuse or invalid name is null', () => {
  assert.equal(mapIdFromName(''), null);
  assert.equal(mapIdFromName(null), null);
  assert.equal(mapIdFromName('cs_office'), null);
  assert.equal(mapIdFromName('ar_shoots'), null);
  assert.equal(mapIdFromName('de_'), null);
  assert.equal(mapIdFromName(' de_mirage '), null);
  assert.equal(mapIdFromName('De_Mirage'), null);
  assert.equal(mapIdFromName('de mirage'), null);
  assert.equal(mapIdFromName('de_' + 'x'.repeat(62)), null);
});

test('mapPath: the page path of an official map, or null', () => {
  assert.equal(mapPath('de_inferno'), '/map/de_inferno');
  assert.equal(mapPath('workshop/1/de_inferno'), null);
  assert.equal(mapPath('bad name'), null);
});
