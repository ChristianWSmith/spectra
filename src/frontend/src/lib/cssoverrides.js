// CSS overrides: a small user-editable stylesheet layered on top of the base
// theme and text size. The base stays where it was: the light/dark attribute on
// :root (theme.js applyTheme) and the inline font size on :root (fontsize.js
// applyFontSize). The override text adds colour and size rules on top, and the
// Settings buttons insert those rules into the editor.
//
// This module is pure (no DOM, no bindings) so node --test can pin the snippet
// builder, the idempotent replace and the reset. The DOM and kvstore glue lives
// in cssoverrides-apply.js.

export const STYLE_ID = 'spectra-overrides'; // the <style> element in <head>
export const PREF = 'css_overrides'; // kvstore key (prefs.go)
export const CACHE_KEY = 'spectra:css-overrides'; // localStorage pre-paint cache

// The three text sizes, in px. fontsize.js re-exports its SIZES from here.
export const FONT_SIZE_PX = { small: '13px', medium: '15px', large: '17px' };

// The buttons, in the order the Settings panel shows them.
export const OVERRIDE_KEYS = ['light', 'dark', 'small', 'medium', 'large'];

// Each block is wrapped in a begin/end comment pair named after the button, so
// a second click finds the block and replaces it rather than appending.
const BODY = {
  // Colour rules are scoped to the base attribute, so they only apply while
  // that theme is the base (the button sets both, so they agree).
  light: [
    ':root[data-theme="light"] {',
    '  --bg: #ffffff;',
    '  --panel: #f8f8f8;',
    '  --text: #333333;',
    '  --muted: #616161;',
    '}',
  ],
  dark: [
    ':root[data-theme="dark"] {',
    '  --bg: #1f1f1f;',
    '  --panel: #181818;',
    '  --text: #cccccc;',
    '  --muted: #989898;',
    '}',
  ],
  // !important is needed: applyFontSize writes an inline font-size on :root,
  // which beats any stylesheet rule that is not important.
  small: [':root {', `  font-size: ${FONT_SIZE_PX.small} !important;`, '}'],
  medium: [':root {', `  font-size: ${FONT_SIZE_PX.medium} !important;`, '}'],
  large: [':root {', `  font-size: ${FONT_SIZE_PX.large} !important;`, '}'],
};

const NAME = { light: 'Light', dark: 'Dark', small: 'Small', medium: 'Medium', large: 'Large' };

const isKey = (key) => Object.prototype.hasOwnProperty.call(BODY, key);

const beginMarker = (key) => `/* Spectra override: ${NAME[key]} */`;
const endMarker = (key) => `/* end Spectra override: ${NAME[key]} */`;

// blockText is the full CSS block a button inserts (begin marker, rules, end marker).
export function blockText(key) {
  if (!isKey(key)) throw new Error(`unknown override: ${key}`);
  return [beginMarker(key), ...BODY[key], endMarker(key)].join('\n');
}

// insertText is what a first click inserts at the cursor: the block on its own
// lines, so it does not run into the text around it.
export function insertText(key) {
  return `\n${blockText(key)}\n`;
}

// blockBounds finds an existing block for key: { start, end } offsets (end is
// exclusive), or null when the text has no block for it.
export function blockBounds(text, key) {
  if (!isKey(key)) return null;
  const s = text.indexOf(beginMarker(key));
  if (s < 0) return null;
  const e = text.indexOf(endMarker(key), s);
  if (e < 0) return null;
  return { start: s, end: e + endMarker(key).length };
}

// replaceBlock swaps the existing block for key with a fresh copy and returns the
// new text. It returns null when there is no block for key, so the caller inserts
// instead. Clicking the same button twice gives the same text both times.
export function replaceBlock(text, key) {
  const b = blockBounds(text, key);
  if (!b) return null;
  return text.slice(0, b.start) + blockText(key) + text.slice(b.end);
}

// resetText is the cleared override: no rules, the base theme and size only.
export function resetText() {
  return '';
}

// normalizeOverrides maps anything stored (missing, null, wrong-typed) to a string.
export function normalizeOverrides(v) {
  return typeof v === 'string' ? v : '';
}
