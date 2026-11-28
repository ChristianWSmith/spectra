// Tests for the Profile scope controls as URL state (DESIGN 5.2, IMPLEMENTATION C4).
// Run: node --test src/lib/profilescope.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { parseHash, buildHash } from './router.js';
import {
  PROFILE_SCOPE_DEFAULTS,
  parseProfileScope,
  profileScopeQuery,
  profileScopeChips,
} from './profilescope.js';

const STEAM = '76561198012345678';

test('no query gives the spec defaults', () => {
  assert.deepEqual(parseProfileScope(undefined), PROFILE_SCOPE_DEFAULTS);
  assert.deepEqual(parseProfileScope({}), { mode: '5v5', window: '30m', map: 'all', side: 'both', baseline: 'own' });
});

test('defaults are never written back to the URL', () => {
  assert.deepEqual(profileScopeQuery(PROFILE_SCOPE_DEFAULTS), {});
  assert.deepEqual(profileScopeChips(PROFILE_SCOPE_DEFAULTS), []);
});

test('valid values round-trip through the player route', () => {
  const scope = { ...PROFILE_SCOPE_DEFAULTS, window: 'custom:2026-01-01,2026-03-31', map: 'de_mirage', side: 'ct', baseline: 'own-map' };
  const hash = buildHash(`/player/${STEAM}`, profileScopeQuery(scope));
  const route = parseHash(hash);
  assert.equal(route.name, 'player');
  assert.equal(route.steamId, STEAM);
  assert.deepEqual(parseProfileScope(route.query), scope);
});

test('invalid values fall back to their defaults', () => {
  const s = parseProfileScope({ window: 'yesterday', map: 'De Mirage!', side: 'both2', baseline: 'x', mode: '' });
  assert.deepEqual(s, PROFILE_SCOPE_DEFAULTS);
});

test('custom windows need ISO dates in order', () => {
  assert.equal(parseProfileScope({ window: 'custom:2026-03-31,2026-01-01' }).window, '30m');
  assert.equal(parseProfileScope({ window: 'custom:2026-1-1,2026-03-31' }).window, '30m');
  assert.equal(parseProfileScope({ window: 'custom:2026-01-01,2026-03-31' }).window, 'custom:2026-01-01,2026-03-31');
});

test('previous-window baseline is refused for all time', () => {
  const s = parseProfileScope({ window: 'all', baseline: 'previous' });
  assert.equal(s.window, 'all');
  assert.equal(s.baseline, 'own');
  assert.equal(parseProfileScope({ window: '90d', baseline: 'previous' }).baseline, 'previous');
});

test('chips list only the active controls, in key order', () => {
  const s = parseProfileScope({ side: 'ct', map: 'de_inferno' });
  assert.deepEqual(profileScopeChips(s), [
    { key: 'map', value: 'de_inferno' },
    { key: 'side', value: 'ct' },
  ]);
});
