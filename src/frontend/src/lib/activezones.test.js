// The map's active zone set reads (activezones.js) over the binding stubs: one read per map until
// notifyZoneSetsChanged, which re-reads every subscriber; a map with no active set has no zones.
import test from 'node:test';
import assert from 'node:assert/strict';
import { installBindingStubs } from '../../test/install-binding-stubs.mjs';

installBindingStubs();
const stubs = await import('../../test/stubs/bindings.mjs');
const { loadActiveZoneMeta, subscribeActiveZones, notifyZoneSetsChanged } = await import('./activezones.js');

const square = [[0, 0], [10, 0], [10, 10], [0, 10]];
const setOf = (label) => ({ id: 1, name: 'set', map: 'de_mirage', origin: 'user', zones: [{ name: 'z', label, polygon: square }] });

function reset() {
  stubs.resetCalls();
  for (const k of Object.keys(stubs.handlers)) delete stubs.handlers[k];
  notifyZoneSetsChanged();
  stubs.resetCalls();
}

const settle = () => new Promise((r) => setTimeout(r, 0));

test('loadActiveZoneMeta reads the active set once per map, as a zone meta', async () => {
  reset();
  stubs.handlers.GetActiveZoneSet = () => [setOf('Room'), true];
  const a = await loadActiveZoneMeta('de_mirage');
  const b = await loadActiveZoneMeta('de_mirage');
  assert.deepEqual(a.places.map((p) => p.label), ['Room']);
  assert.equal(b, a, 'the second lookup is the cached meta');
  assert.equal(stubs.callCount('GetActiveZoneSet'), 1);
});

test('loadActiveZoneMeta: a map with no active set has no zones', async () => {
  reset();
  stubs.handlers.GetActiveZoneSet = () => [null, false];
  assert.deepEqual((await loadActiveZoneMeta('de_vertigo')).places, []);
});

test('loadActiveZoneMeta with no map has no zones and reads nothing', async () => {
  reset();
  assert.deepEqual((await loadActiveZoneMeta('')).places, []);
  assert.equal(stubs.callCount('GetActiveZoneSet'), 0);
});

test('subscribeActiveZones re-reads after notifyZoneSetsChanged, and stops after unsubscribe', async () => {
  reset();
  let current = 'First';
  stubs.handlers.GetActiveZoneSet = () => [setOf(current), true];
  const seen = [];
  const off = subscribeActiveZones('de_nuke', (meta) => seen.push(meta.places.map((p) => p.label)));
  await settle();
  assert.deepEqual(seen, [['First']]);

  current = 'Second';
  notifyZoneSetsChanged();
  await settle();
  assert.deepEqual(seen.at(-1), ['Second']);

  off();
  const before = seen.length;
  current = 'Third';
  notifyZoneSetsChanged();
  await settle();
  assert.equal(seen.length, before, 'no delivery after unsubscribe');
});
