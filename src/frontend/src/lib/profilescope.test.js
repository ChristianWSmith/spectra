// Tests for the Profile scope controls as URL state (DESIGN 5.2, IMPLEMENTATION C4).
// The window grammar is the one Go parses (internal/metrics/scope.go, ParseWindow).
// Run: node --test src/lib/profilescope.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { parseHash, buildHash } from './router.js';
import {
  PROFILE_SCOPE_DEFAULTS,
  parseProfileScope,
  parseWindow,
  profileScopeQuery,
  profileScopeChips,
} from './profilescope.js';

const STEAM = '76561198012345678';

test('no query gives the spec defaults', () => {
  assert.deepEqual(parseProfileScope(undefined), PROFILE_SCOPE_DEFAULTS);
  assert.deepEqual(parseProfileScope({}), { mode: 'all', window: '30', map: 'all', side: 'all', baseline: 'all_other' });
});

test('defaults are never written back to the URL', () => {
  assert.deepEqual(profileScopeQuery(PROFILE_SCOPE_DEFAULTS), {});
  assert.deepEqual(profileScopeChips(PROFILE_SCOPE_DEFAULTS), []);
});

test('valid values round-trip through the player route', () => {
  const scope = { ...PROFILE_SCOPE_DEFAULTS, mode: '5v5', window: '50', map: 'de_mirage', side: 'ct', baseline: 'same_map' };
  const hash = buildHash(`/player/${STEAM}`, profileScopeQuery(scope));
  const route = parseHash(hash);
  assert.equal(route.name, 'player');
  assert.equal(route.steamId, STEAM);
  assert.deepEqual(parseProfileScope(route.query), scope);
});

test('the mode is the stored match mode, or all', () => {
  assert.equal(parseProfileScope({ mode: '2v2' }).mode, '2v2');
  assert.equal(parseProfileScope({ mode: 'all' }).mode, 'all');
  assert.equal(parseProfileScope({ mode: 'Bad Mode' }).mode, 'all');
  assert.deepEqual(profileScopeQuery({ ...PROFILE_SCOPE_DEFAULTS, mode: '2v2' }), { mode: '2v2' });
});

test('invalid values fall back to their defaults', () => {
  const s = parseProfileScope({ window: 'yesterday', map: 'De Mirage!', side: 'both', baseline: 'own', mode: '' });
  assert.deepEqual(s, PROFILE_SCOPE_DEFAULTS);
});

test('the old vocabulary is refused: side both, mode 5v5, durations', () => {
  assert.equal(parseProfileScope({ side: 'both' }).side, 'all');
  assert.equal(parseProfileScope({ mode: '5v5' }).mode, '5v5'); // a valid name, not a filter alias
  assert.equal(parseProfileScope({ window: '30m' }).window, '30');
  assert.equal(parseProfileScope({ window: '90d' }).window, '30');
  assert.equal(parseProfileScope({ baseline: 'own-map' }).baseline, 'all_other');
});

test('window accepts a positive integer or all, nothing else', () => {
  for (const w of ['all', '1', '30', '2147483647']) assert.equal(parseWindow(w), w, w);
  for (const w of ['', '0', '-1', '+5', '030', '30m', '90d', 'last 30', 'ALL', '2147483648', '99999999999999999999', '3.5', ' 30', undefined, 30]) {
    assert.equal(parseWindow(w), null, String(w));
  }
  assert.equal(parseProfileScope({ window: 'all' }).window, 'all');
  assert.equal(parseProfileScope({ window: '2147483648' }).window, '30');
});

test('previous baseline is refused for all matches', () => {
  const s = parseProfileScope({ window: 'all', baseline: 'previous' });
  assert.equal(s.window, 'all');
  assert.equal(s.baseline, 'all_other');
  assert.equal(parseProfileScope({ window: '90', baseline: 'previous' }).baseline, 'previous');
});

test('same_map baseline is refused with map all', () => {
  assert.equal(parseProfileScope({ map: 'all', baseline: 'same_map' }).baseline, 'all_other');
  assert.equal(parseProfileScope({ map: 'de_mirage', baseline: 'same_map' }).baseline, 'same_map');
  assert.equal(parseProfileScope({ baseline: 'none' }).baseline, 'none');
});

test('chips list only the active controls, in key order', () => {
  const s = parseProfileScope({ side: 'ct', map: 'de_inferno' });
  assert.deepEqual(profileScopeChips(s), [
    { key: 'map', value: 'de_inferno' },
    { key: 'side', value: 'ct' },
  ]);
});
