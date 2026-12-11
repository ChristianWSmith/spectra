// The map's active zone set reads (activezones.svelte.js) over the binding stubs: one read per map until
// notifyZoneSetsChanged — or the spectra:zone-sets-changed announcement Go emits for a write the
// editor never saw — which re-reads every subscriber; a map with no active set has no zones.
import test from 'node:test';
import assert from 'node:assert/strict';
import { installBindingStubs } from '../../test/install-binding-stubs.mjs';
import { installRuneModuleHook } from '../../test/rune-module-hook.mjs';

installBindingStubs();
// activezones.svelte.js holds the $state zoneEpoch: compile it for node (see the hook's header).
installRuneModuleHook();
const stubs = await import('../../test/stubs/bindings.mjs');
// The same module services.js/activezones.svelte.js resolve '@wailsio/runtime' to (the stub hooks
// redirect by specifier, so the URL matches): fire() dispatches what Go emits.
const { fire } = await import('../../test/stubs/wails-runtime.mjs');
const { loadActiveZoneMeta, subscribeActiveZones, notifyZoneSetsChanged } = await import('./activezones.svelte.js');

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

// A zone-set change announced from OUTSIDE the editor — a re-extraction's rewritten extracted
// sets, a plugin's sets on install/enable/remove — reaches this module as
// spectra:zone-sets-changed (Go emits it once the write's transaction has committed; see
// eventZoneSetsChanged). It must do exactly what notifyZoneSetsChanged does: drop the meta cache
// and re-read every subscriber, with no editor call in sight.
test('a zone-set change announced from outside the editor drops the meta cache and re-reads subscribers', async () => {
  reset();
  let current = 'First';
  stubs.handlers.GetActiveZoneSet = () => [setOf(current), true];

  const seen = [];
  const off = subscribeActiveZones('de_ancient', (meta) => seen.push(meta.places.map((p) => p.label)));
  await settle();
  assert.deepEqual(seen, [['First']]);
  assert.equal(stubs.callCount('GetActiveZoneSet'), 1, 'one read for the first load');

  // The one-shot path shares the meta cache: a second lookup reads nothing.
  const cached = await loadActiveZoneMeta('de_ancient');
  assert.deepEqual(cached.places.map((p) => p.label), ['First']);
  assert.equal(stubs.callCount('GetActiveZoneSet'), 1, 'the meta cache serves the second lookup');

  current = 'Second';
  fire('spectra:zone-sets-changed', {});
  await settle();
  assert.deepEqual(seen.at(-1), ['Second'], 'the subscriber re-read the new set');
  assert.equal(stubs.callCount('GetActiveZoneSet'), 2, 'the announcement re-reads once');

  // ... and the one-shot path is behind the same dropped cache: its next lookup is a
  // fresh read (served from the entry the subscriber's re-read just stored).
  const fresh = await loadActiveZoneMeta('de_ancient');
  assert.notEqual(fresh, cached, 'the meta cache dropped: the next lookup is not the old meta');
  assert.deepEqual(fresh.places.map((p) => p.label), ['Second']);
  assert.equal(stubs.callCount('GetActiveZoneSet'), 2, 'the announcement cost one read for both paths');

  off();
});
