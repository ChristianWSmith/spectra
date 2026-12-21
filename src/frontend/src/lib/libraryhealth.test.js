// libraryhealth.test.js — the boot gate for a damaged library. A corrupt
// health answer must issue no LibraryService read and must not let the warm
// pass start; a healthy answer keeps the boot reads; a failed check boots as
// healthy; the reset sends only the confirmation token.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { installBindingStubs } from '../../test/install-binding-stubs.mjs';

installBindingStubs();
const { checkLibraryHealth, shouldWarm, bootLibraryReads, resetLibrary, RESET_LIBRARY_TOKEN } =
  await import('./libraryhealth.js');

const corrupt = { ok: false, message: 'Library is corrupted', detail: 'x', canReset: true, restart: false };
const healthy = { ok: true, message: '', detail: '', canReset: false, restart: false };
const libraryRoute = { name: 'library', query: { map: 'de_dust2' } };

function reads() {
  const calls = [];
  return {
    calls,
    matches: (q) => calls.push(['matches', q]),
    jobs: () => calls.push(['jobs']),
  };
}

test('a corrupt library issues zero library reads at boot', () => {
  const r = reads();
  assert.equal(bootLibraryReads(corrupt, libraryRoute, r), false);
  assert.deepEqual(r.calls, []);
});

test('a corrupt library does not schedule the warm pass', () => {
  assert.equal(shouldWarm(corrupt), false);
  assert.equal(shouldWarm(null), false, 'an unanswered check must not warm either');
});

test('a healthy library keeps the Library route boot reads, with its query', () => {
  const r = reads();
  assert.equal(bootLibraryReads(healthy, libraryRoute, r), true);
  assert.deepEqual(r.calls, [['matches', { map: 'de_dust2', player: '' }], ['jobs']]);
  assert.equal(shouldWarm(healthy), true);
});

test('a healthy library on another route reads nothing at boot', () => {
  const r = reads();
  assert.equal(bootLibraryReads(healthy, { name: 'maps', query: {} }, r), false);
  assert.deepEqual(r.calls, []);
});

test('a failed health check boots as healthy', async () => {
  const h = await checkLibraryHealth(async () => {
    throw new Error('bridge down');
  });
  assert.equal(h.ok, true);
});

test('checkLibraryHealth passes the backend answer through', async () => {
  assert.deepEqual(await checkLibraryHealth(async () => corrupt), corrupt);
});

test('resetLibrary sends only the confirmation token', async () => {
  let sent = null;
  await resetLibrary(async (t) => {
    sent = t;
  });
  assert.equal(sent, RESET_LIBRARY_TOKEN);
});
