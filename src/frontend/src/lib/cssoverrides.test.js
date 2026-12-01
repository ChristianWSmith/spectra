// cssoverrides.test.js — the pure parts of the CSS overrides: each button's
// block, the idempotent replace (a second click replaces, never appends), and
// the reset. Run: node --test src/lib/cssoverrides.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import {
  OVERRIDE_KEYS,
  FONT_SIZE_PX,
  blockText,
  insertText,
  blockBounds,
  replaceBlock,
  resetText,
  normalizeOverrides,
} from './cssoverrides.js';

const count = (hay, needle) => hay.split(needle).length - 1;

test('every button builds a block wrapped in its own begin and end comments', () => {
  const names = { light: 'Light', dark: 'Dark', small: 'Small', medium: 'Medium', large: 'Large' };
  for (const key of OVERRIDE_KEYS) {
    const b = blockText(key);
    assert.ok(b.startsWith(`/* Spectra override: ${names[key]} */\n`), key);
    assert.ok(b.endsWith(`\n/* end Spectra override: ${names[key]} */`), key);
    assert.equal(count(b, '{'), count(b, '}'), `${key}: braces balance`);
  }
});

test('theme buttons insert colour rules scoped to the base attribute', () => {
  assert.match(blockText('light'), /:root\[data-theme="light"\] \{[\s\S]*--bg: #ffffff;/);
  assert.match(blockText('dark'), /:root\[data-theme="dark"\] \{[\s\S]*--bg: #1f1f1f;/);
});

test('size buttons insert an important root font-size at the three px values', () => {
  assert.deepEqual(FONT_SIZE_PX, { small: '13px', medium: '15px', large: '17px' });
  for (const sz of ['small', 'medium', 'large']) {
    assert.ok(blockText(sz).includes(`font-size: ${FONT_SIZE_PX[sz]} !important;`), sz);
    assert.ok(blockText(sz).includes(':root {'), sz);
  }
});

test('an unknown key is refused, not guessed', () => {
  assert.throws(() => blockText('huge'));
  assert.equal(blockBounds('x', 'huge'), null);
  assert.equal(replaceBlock('x', 'huge'), null);
});

test('a first click has no block to replace; the insert text carries the block once', () => {
  assert.equal(replaceBlock('body { margin: 0; }\n', 'small'), null);
  const ins = insertText('small');
  assert.equal(count(ins, blockText('small')), 1);
  assert.ok(ins.startsWith('\n') && ins.endsWith('\n'));
});

test('clicking the same button twice replaces the block and does not append', () => {
  const once = 'p { color: red; }\n' + insertText('large');
  const twice = replaceBlock(once, 'large');
  assert.notEqual(twice, null);
  assert.equal(count(twice, '/* Spectra override: Large */'), 1, 'one begin marker');
  assert.equal(count(twice, 'font-size: 17px !important;'), 1, 'one font-size rule');
  // Idempotent: a third click changes nothing.
  assert.equal(replaceBlock(twice, 'large'), twice);
});

test('replacing one block keeps the user text around it and the other blocks', () => {
  const base = 'h1 { font: serif; }\n' + insertText('light') + '/* my note */\n' + insertText('small');
  const edited = replaceBlock(base, 'light');
  assert.ok(edited.startsWith('h1 { font: serif; }\n'));
  assert.ok(edited.includes('/* my note */'));
  assert.equal(count(edited, blockText('small')), 1, 'the size block is untouched');
  assert.equal(count(edited, blockText('light')), 1, 'the light block is replaced in place');
});

test('a block that was edited inside its markers is still replaced whole', () => {
  const text = insertText('dark').replace('--bg: #1f1f1f;', '--bg: #000000;');
  const fixed = replaceBlock(text, 'dark');
  assert.ok(fixed.includes('--bg: #1f1f1f;'));
  assert.ok(!fixed.includes('#000000'));
});

test('a light block and a dark block coexist: switching theme inserts the other', () => {
  const afterLight = insertText('light');
  assert.equal(replaceBlock(afterLight, 'dark'), null, 'no dark block yet: the caller inserts it');
  const both = afterLight + insertText('dark');
  assert.equal(count(both, '/* Spectra override: Light */'), 1);
  assert.equal(count(both, '/* Spectra override: Dark */'), 1);
});

test('reset clears the text to nothing, and no block remains to replace', () => {
  const text = insertText('small') + insertText('dark');
  assert.equal(resetText(), '');
  assert.equal(replaceBlock(resetText(), 'small'), null);
});

test('normalizeOverrides maps missing and wrong-typed stored values to empty text', () => {
  assert.equal(normalizeOverrides(null), '');
  assert.equal(normalizeOverrides(undefined), '');
  assert.equal(normalizeOverrides(42), '');
  assert.equal(normalizeOverrides({ css: 'x' }), '');
  assert.equal(normalizeOverrides('p{}'), 'p{}');
});
