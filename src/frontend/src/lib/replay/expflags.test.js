// expflags — the dev-only experiment switches (`&exp=` on a probe hash).
// Pins the parse contract: only a probe=1 hash with known names yields a
// flag; everything else is inert.

import test from 'node:test';
import assert from 'node:assert/strict';

import { parseExpFlags, EXP_FLAG_NAMES } from './expflags.js';

test('parseExpFlags: known names under probe=1 are active', () => {
  const set = parseExpFlags('#/replay/5?probe=1&exp=noshadow,nofire');
  assert.deepEqual([...set].sort(), ['nofire', 'noshadow']);
});

test('parseExpFlags: unknown names are ignored, never thrown', () => {
  const set = parseExpFlags('#/replay/5?probe=1&exp=bogus,nosmoke,,;drop');
  assert.deepEqual([...set], ['nosmoke']);
});

test('parseExpFlags: inert without probe=1 or without the exp param', () => {
  assert.equal(parseExpFlags('#/replay/5?exp=noshadow').size, 0);
  assert.equal(parseExpFlags('#/replay/5?probe=0&exp=noshadow').size, 0);
  assert.equal(parseExpFlags('#/replay/5?probe=1').size, 0);
  assert.equal(parseExpFlags('#/replay/5').size, 0);
});

test('parseExpFlags: non-string or empty input yields an empty set', () => {
  assert.equal(parseExpFlags(undefined).size, 0);
  assert.equal(parseExpFlags(null).size, 0);
  assert.equal(parseExpFlags('').size, 0);
});

test('EXP_FLAG_NAMES lists every documented switch', () => {
  for (const name of ['noshadow', 'nosmoke', 'nofire', 'nofx', 'nodomfx', 'nocards', 'nofeed', 'cardmut']) {
    assert.ok(EXP_FLAG_NAMES.includes(name), name);
  }
});
