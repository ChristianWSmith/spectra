// The CS2 data screen's copy must not promise that the screen closes by itself: it stays open until
// Done (or Close, Escape, the backdrop when allowed). Guards the strings and the user guide.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

import { common } from './strings/common.js';

const BY_ITSELF = /closes? (the (screen|window|dialog)|itself|by itself|on its own|when it is done)/i;

test('no CS2 data string says the screen closes by itself or when it is done', () => {
  for (const key of ['cs2SetupLocked', 'cs2SetupLockedFromSettings', 'cs2DoneLine', 'cs2DoneButton', 'cs2SetupClose']) {
    assert.ok(common[key] !== undefined, `${key} exists`);
    assert.doesNotMatch(common[key], BY_ITSELF, key);
  }
  assert.equal(common.cs2SetupLocked, 'Done is available once the CS2 data is ready.');
});

test('the user guide does not say the CS2 data screen closes by itself', () => {
  const guide = readFileSync(new URL('./docs/manuals/user-guide-content.js', import.meta.url), 'utf8');
  assert.doesNotMatch(guide, /closes the screen by itself/i);
  assert.doesNotMatch(guide, /closes when it is done/i);
});
