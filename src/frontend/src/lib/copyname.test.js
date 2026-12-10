// copyname.test.js — the naming rule for a copy of a saved element
// (copyname.js): the sequence profile → profile-copy → profile-copy-2 →
// profile-copy-3, the source's own suffix stripped first so no copy ever
// becomes profile-copy-copy, and the per-type cap applied to the base.
import test from 'node:test';
import assert from 'node:assert/strict';
import { nextCopyName } from './copyname.js';

test('a plain name gains the -copy suffix', () => {
  assert.equal(nextCopyName('profile'), 'profile-copy');
  assert.equal(nextCopyName('adr_avg'), 'adr_avg-copy');
});

test('copying a -copy name increments it instead of stacking', () => {
  assert.equal(nextCopyName('profile-copy'), 'profile-copy-2');
  assert.equal(nextCopyName('profile-copy-2'), 'profile-copy-3');
  assert.equal(nextCopyName('profile-copy-9'), 'profile-copy-10');
});

test('the suffix is appended as-is — no case folding', () => {
  assert.equal(nextCopyName('Profile'), 'Profile-copy');
  assert.equal(nextCopyName('Profile-copy'), 'Profile-copy-2');
});

test('a -copy token that is not trailing is left alone', () => {
  assert.equal(nextCopyName('copy-copycat'), 'copy-copycat-copy');
  assert.equal(nextCopyName('my-copy-list'), 'my-copy-list-copy');
});

test('a name that is only its suffix is not extended into -copy-2', () => {
  assert.equal(nextCopyName('copy'), 'copy-copy');
  assert.equal(nextCopyName('-copy'), '-copy-copy');
});

test('the cap truncates the BASE so the suffix still fits', () => {
  // 60 runes (the component / zone-set cap): the result never exceeds it.
  const capped = nextCopyName('a'.repeat(60), 60);
  assert.equal([...capped].length, 60);
  assert.ok(capped.endsWith('-copy'));
  // A name already carrying the suffix: the incremented suffix fits too.
  const again = nextCopyName(capped, 60);
  assert.equal([...again].length, 60);
  assert.ok(again.endsWith('-copy-2'));
  // The 64-character metric-name cap keeps the lowercase name valid.
  const metric = nextCopyName('m'.repeat(64), 64);
  assert.equal([...metric].length, 64);
  assert.match(metric, /^[a-z0-9][a-z0-9_-]{0,63}$/);
});

test('no cap and an empty name pass through the rule unchanged', () => {
  assert.equal(nextCopyName('profile', 0), 'profile-copy');
  assert.equal(nextCopyName(''), '-copy');
});
