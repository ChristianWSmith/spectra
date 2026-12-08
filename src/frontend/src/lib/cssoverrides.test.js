// cssoverrides.test.js — the pure parts of the CSS overrides: each button's
// block, applyPreset (one block per category, user text untouched, blocks from
// the previous version removed), and the reset. Run: node --test src/lib/cssoverrides.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import {
  OVERRIDE_KEYS,
  FONT_SIZE_PX,
  COLORBLIND_TOKENS,
  blockText,
  applyPreset,
  clearCategory,
  resetText,
  normalizeOverrides,
} from './cssoverrides.js';

const count = (hay, needle) => hay.split(needle).length - 1;
const L = blockText('light');
const D = blockText('dark');
const S = blockText('small');
const M = blockText('medium');
const G = blockText('large');

// The blocks the previous app version wrote, frozen as literal text: an old
// block must be recognised by its exact text, whatever the code says now.
const OLD_LIGHT = [
  '/* Spectra override: Light */',
  ':root[data-theme="light"] {',
  '  --bg: #ffffff;',
  '  --panel: #f8f8f8;',
  '  --text: #333333;',
  '  --muted: #616161;',
  '}',
  '/* end Spectra override: Light */',
].join('\n');
const OLD_DARK = [
  '/* Spectra override: Dark */',
  ':root[data-theme="dark"] {',
  '  --bg: #1f1f1f;',
  '  --panel: #181818;',
  '  --text: #cccccc;',
  '  --muted: #989898;',
  '}',
  '/* end Spectra override: Dark */',
].join('\n');
const OLD_SMALL = [
  '/* Spectra override: Small */',
  ':root {',
  '  font-size: 13px !important;',
  '}',
  '/* end Spectra override: Small */',
].join('\n');

test('every button builds a block wrapped in start and end markers naming its category and variant', () => {
  const category = { light: 'theme', dark: 'theme', small: 'size', medium: 'size', large: 'size' };
  for (const key of OVERRIDE_KEYS) {
    const b = blockText(key);
    assert.ok(b.startsWith(`/* Spectra override start (${category[key]}: ${key}) */\n`), key);
    assert.ok(b.endsWith(`\n/* Spectra override end (${category[key]}: ${key}) */`), key);
    assert.equal(count(b, '{'), count(b, '}'), `${key}: braces balance`);
  }
});

test('theme buttons insert colour rules scoped to the base attribute', () => {
  assert.match(L, /:root\[data-theme="light"\] \{[\s\S]*--bg: #ffffff;/);
  assert.match(D, /:root\[data-theme="dark"\] \{[\s\S]*--bg: #1f1f1f;/);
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
  assert.throws(() => applyPreset('x', 'huge'));
});

test('a first click on empty text inserts the block once', () => {
  assert.equal(applyPreset('', 'small'), S + '\n');
});

test('a first click after user text puts the block on its own line', () => {
  assert.equal(applyPreset('p { margin: 0; }', 'small'), 'p { margin: 0; }\n' + S + '\n');
  assert.equal(applyPreset('p { margin: 0; }\n', 'small'), 'p { margin: 0; }\n' + S + '\n');
});

test('light then dark leaves only the dark block, where the light one was', () => {
  const text = applyPreset(applyPreset('p{}\n', 'light'), 'dark');
  assert.equal(text, 'p{}\n' + D + '\n');
  assert.equal(count(text, '/* Spectra override start (theme: light) */'), 0);
});

test('dark then light leaves only the light block', () => {
  assert.equal(applyPreset(applyPreset('p{}\n', 'dark'), 'light'), 'p{}\n' + L + '\n');
});

test('sizes step A to B to C with one size block at a time', () => {
  let t = 'p{}\n';
  t = applyPreset(t, 'small');
  t = applyPreset(t, 'medium');
  assert.equal(t, 'p{}\n' + M + '\n');
  t = applyPreset(t, 'large');
  assert.equal(t, 'p{}\n' + G + '\n');
  assert.equal(count(t, 'font-size:'), 1);
});

test('theme and size are independent: each category keeps one block', () => {
  let t = applyPreset('', 'light');
  t = applyPreset(t, 'small');
  t = applyPreset(t, 'dark');
  assert.equal(count(t, '/* Spectra override start (theme: dark) */'), 1);
  assert.equal(count(t, '/* Spectra override start (theme: light) */'), 0);
  assert.equal(count(t, '/* Spectra override start (size: small) */'), 1);
  t = applyPreset(t, 'large');
  assert.equal(count(t, '/* Spectra override start (size: small) */'), 0);
  assert.equal(count(t, '/* Spectra override start (size: large) */'), 1);
  assert.equal(count(t, '/* Spectra override start (theme: dark) */'), 1, 'the theme block is untouched');
});

test('user CSS before, between and after the blocks is preserved exactly', () => {
  const text = 'before {}\n' + L + '\nmid {}\n' + S + '\nafter {}\n';
  assert.equal(applyPreset(text, 'dark'), 'before {}\n' + D + '\nmid {}\n' + S + '\nafter {}\n');
  assert.equal(applyPreset(text, 'medium'), 'before {}\n' + L + '\nmid {}\n' + M + '\nafter {}\n');
});

test('old-format blocks are removed, and a stack of duplicates collapses to one', () => {
  const stacked = 'a{}\n' + OLD_LIGHT + '\nb{}\n' + OLD_DARK + '\n' + OLD_LIGHT + '\n' + OLD_LIGHT + '\n';
  assert.equal(applyPreset(stacked, 'light'), 'a{}\n' + L + '\n' + 'b{}\n');
  assert.equal(applyPreset('p{}\n' + OLD_LIGHT + '\n', 'dark'), 'p{}\n' + D + '\n');
  assert.equal(applyPreset('p{}\n' + OLD_SMALL + '\n', 'large'), 'p{}\n' + G + '\n');
});

test('an old block edited so it no longer matches is left alone, and the new block is added', () => {
  const edited = OLD_DARK.replace('--bg: #1f1f1f;', '--bg: #000000;');
  const text = 'p{}\n' + edited + '\n';
  const out = applyPreset(text, 'dark');
  assert.ok(out.startsWith('p{}\n' + edited + '\n'), 'the edited old block and the text around it are kept');
  assert.equal(count(out, D), 1, 'the new dark block is appended');
});

test('a start marker with no end never swallows the CSS after it', () => {
  const stray = '/* Spectra override start (theme: light) */';
  const text = 'x{}\n' + stray + '\nuser { color: red; }\n';
  assert.equal(applyPreset(text, 'dark'), 'x{}\n' + stray + '\nuser { color: red; }\n' + D + '\n');
});

test('an unterminated start does not pair with a later block', () => {
  const stray = '/* Spectra override start (theme: light) */';
  const text = stray + '\nuser {}\n' + L + '\n';
  const out = applyPreset(text, 'dark');
  assert.ok(out.startsWith(stray + '\nuser {}\n'), 'the stray start and the user CSS after it are kept');
  assert.equal(count(out, L), 0, 'the real light block is removed');
  assert.ok(out.endsWith(D + '\n'));
});

test('a new-format block edited inside is removed whole', () => {
  const edited = L.replace('--bg: #ffffff;', '--bg: #000000;');
  assert.equal(applyPreset('p{}\n' + edited + '\n', 'dark'), 'p{}\n' + D + '\n');
});

test('clicking the active preset again is idempotent: one copy, no blank lines added', () => {
  const texts = ['', 'p{}', 'p{}\n', 'a{}\n' + OLD_LIGHT + '\nb{}\n', 'x{}\n' + S + '\ny{}\n'];
  for (const key of OVERRIDE_KEYS) {
    for (const t of texts) {
      const once = applyPreset(t, key);
      assert.equal(applyPreset(once, key), once, `${key} on ${JSON.stringify(t)}`);
      assert.equal(count(once, blockText(key)), 1, `${key}: one copy`);
    }
  }
  let t = 'p{}\n';
  for (let i = 0; i < 5; i++) t = applyPreset(t, 'dark');
  assert.equal(t, 'p{}\n' + D + '\n');
});

test('CRLF text keeps its line endings, and old CRLF blocks are matched', () => {
  const crlf = (s) => s.split('\n').join('\r\n');
  const text = crlf('p{}\n') + crlf(OLD_LIGHT) + '\r\nq{}\r\n';
  assert.equal(applyPreset(text, 'dark'), crlf('p{}\n') + crlf(D) + '\r\nq{}\r\n');
  assert.equal(applyPreset(crlf('p{}\n'), 'small'), crlf('p{}\n' + S + '\n'));
});

test('reset clears the text to nothing, and the next click starts a fresh block', () => {
  assert.equal(resetText(), '');
  assert.equal(applyPreset(resetText(), 'small'), S + '\n');
});

test('normalizeOverrides maps missing and wrong-typed stored values to empty text', () => {
  assert.equal(normalizeOverrides(null), '');
  assert.equal(normalizeOverrides(undefined), '');
  assert.equal(normalizeOverrides(42), '');
  assert.equal(normalizeOverrides({ css: 'x' }), '');
  assert.equal(normalizeOverrides('p{}'), 'p{}');
});

// The colorblind preset: one source of truth with the built-in rules in style-m3b.css.
// Parses the two built-in blocks and fails when the preset's tokens drift from them.
function builtinTokens(selector) {
  const css = readFileSync(new URL('../../public/style-m3b.css', import.meta.url), 'utf8');
  const start = css.indexOf(`\n${selector} {`);
  assert.ok(start >= 0, `built-in block ${selector} is in style-m3b.css`);
  const body = css.slice(css.indexOf('{', start) + 1, css.indexOf('}', start));
  const out = {};
  for (const m of body.matchAll(/(--[\w-]+):\s*(#[0-9a-fA-F]{6})\s*;/g)) out[m[1]] = m[2].toLowerCase();
  return out;
}

test('the colorblind preset matches the built-in colour tokens in style-m3b.css (no drift)', () => {
  assert.deepEqual(COLORBLIND_TOKENS.dark, builtinTokens(':root[data-colorblind="on"]'));
  assert.deepEqual(COLORBLIND_TOKENS.light, builtinTokens(':root[data-theme="light"][data-colorblind="on"]'));
});

test('the colorblind block uses the built-in selectors, so it changes nothing by itself', () => {
  const C = blockText('on');
  assert.ok(C.includes(':root[data-colorblind="on"] {'));
  assert.ok(C.includes(':root[data-theme="light"][data-colorblind="on"] {'));
  for (const [k, v] of Object.entries(COLORBLIND_TOKENS.dark)) assert.ok(C.includes(`  ${k}: ${v};`));
});

test('applyPreset(on) adds one colorblind block, first, and keeps user text after it', () => {
  const user = ':root { --bg: #000; }\n';
  const once = applyPreset(user, 'on');
  assert.equal(count(once, blockText('on')), 1);
  assert.ok(once.indexOf(blockText('on')) < once.indexOf(':root { --bg'), 'the user rule comes later and wins');
  assert.equal(applyPreset(once, 'on'), once, 'clicking On again gives the same text');
  assert.equal(count(applyPreset(applyPreset(once, 'light'), 'on'), blockText('on')), 1, 'theme clicks leave it alone');
});

test('applyPreset(on) replaces an edited colorblind block, and theme or size clicks never touch it', () => {
  const edited = blockText('on').replace('#ba7f14', '#111111');
  const out = applyPreset(edited, 'on');
  assert.equal(count(out, '#111111'), 0, 'the edited copy is replaced');
  assert.equal(count(out, blockText('on')), 1);
  const withTheme = applyPreset(blockText('on') + '\n', 'dark');
  assert.ok(withTheme.includes(blockText('on')), 'the colorblind block survives a theme click');
});

test('clearCategory(colorblind) removes the block and keeps the rest; a missing block is a no-op', () => {
  const text = blockText('on') + '\n' + L + '\n:root { --bg: #000; }\n';
  const off = clearCategory(text, 'colorblind');
  assert.equal(count(off, '(colorblind:'), 0);
  assert.ok(off.includes(L) && off.includes(':root { --bg: #000; }'));
  assert.equal(clearCategory(L + '\n', 'colorblind'), L + '\n');
});

test('reset clears the colorblind block with the rest of the text', () => {
  assert.equal(resetText(), '');
});
