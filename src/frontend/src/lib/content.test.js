import { test } from 'node:test';
import assert from 'node:assert/strict';
import { contentNoticeText } from './content.js';

test('a gun the CS2 data lacks asks for a re-read', () => {
  const text = contentNoticeText({ kind: 'gun', name: 'AK-47', missing: true });
  assert.match(text, /AK-47/);
  assert.match(text, /CS2 data/);
  assert.doesNotMatch(text, /Spectra update/);
});

test('a map the install does not offer names its missing radar and zone data, and says Spectra cannot read it', () => {
  const text = contentNoticeText({ kind: 'map', name: 'de_new' });
  assert.match(text, /de_new/);
  assert.match(text, /radar, zone or line-of-sight/);
  assert.match(text, /can't read/);
  assert.doesNotMatch(text, /Spectra update/);
});

test('a map the install offers but that is not extracted says to turn it on under Maps', () => {
  const text = contentNoticeText({ kind: 'map', name: 'de_nuke', missing: true });
  assert.match(text, /de_nuke/);
  assert.match(text, /Turn it on under Maps/);
});

test('an unsupported gun and an unsupported grenade each say what is affected', () => {
  assert.match(contentNoticeText({ kind: 'gun', name: 'Test Rifle' }), /Counter-strafing stats/);
  assert.match(contentNoticeText({ kind: 'grenade', name: 'Test Grenade' }), /Utility stats/);
});

test('a parser-unnamed weapon names its raw name, or says it has no name', () => {
  assert.match(contentNoticeText({ kind: 'weapon', name: 'xyz_new' }), /\(xyz_new\)/);
  assert.match(contentNoticeText({ kind: 'weapon', name: '' }), /could not name/);
});

test('a supported map whose data is not read asks for a re-read, not an update', () => {
  const text = contentNoticeText({ kind: 'map', name: 'de_dust2', missing: true });
  assert.match(text, /CS2 data/);
  assert.doesNotMatch(text, /Spectra update/);
});

test('a map pack read by an older Spectra is named as stale and asks for the same re-read', () => {
  const text = contentNoticeText({ kind: 'map', name: 'de_dust2', stale: true });
  assert.match(text, /de_dust2/);
  assert.match(text, /older version of Spectra/);
  assert.match(text, /CS2 data/);
  assert.doesNotMatch(text, /Spectra update/);
  // A stale pack is not reported as never extracted.
  assert.doesNotMatch(text, /isn't extracted/);
});

test('an unknown kind yields no line', () => {
  assert.equal(contentNoticeText({ kind: 'other', name: 'x' }), '');
});
