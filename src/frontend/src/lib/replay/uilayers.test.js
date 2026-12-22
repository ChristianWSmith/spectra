// Unit tests for the ui_layers pref decode (lib/replay/uilayers.js).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseUiLayers } from './uilayers.js';

const on = (hud, trails = false) => ({ hud, trails });

test('a missing pref (null, undefined) on a fresh profile takes the defaults: score + feed on', () => {
  const want = on({ score: true, feed: true, chat: false, ctrl: false }, false);
  assert.deepEqual(parseUiLayers(null), want);
  assert.deepEqual(parseUiLayers(undefined), want);
});

test('a stored "" is the user choice: everything off', () => {
  assert.deepEqual(parseUiLayers(''), on({ score: false, feed: false, chat: false, ctrl: false }, false));
});

test('a stored list is exactly the ON tokens; unlisted tokens are off', () => {
  assert.deepEqual(parseUiLayers('score'), on({ score: true, feed: false, chat: false, ctrl: false }, false));
  assert.deepEqual(parseUiLayers('score,feed,chat,ctrl,trails'), on({ score: true, feed: true, chat: true, ctrl: true }, true));
  assert.deepEqual(parseUiLayers('trails'), on({ score: false, feed: false, chat: false, ctrl: false }, true));
});

test('a non-string stored value is treated as unset (defaults), not coerced to all off', () => {
  const want = on({ score: true, feed: true, chat: false, ctrl: false }, false);
  assert.deepEqual(parseUiLayers({}), want);
  assert.deepEqual(parseUiLayers(true), want);
  assert.deepEqual(parseUiLayers(0), want);
});
