// CSS overrides: a small user-editable stylesheet layered on top of the base
// theme and text size. The base stays where it was: the light/dark attribute on
// :root (theme.js applyTheme) and the inline font size on :root (fontsize.js
// applyFontSize). The override text adds colour and size rules on top, and the
// Settings buttons insert those rules into the editor.
//
// This module is pure (no DOM, no bindings) so node --test can pin the snippet
// builder, the preset application and the reset. The DOM and kvstore glue lives
// in cssoverrides-apply.js.

export const STYLE_ID = 'spectra-overrides'; // the <style> element in <head>
export const PREF = 'css_overrides'; // kvstore key (prefs.go)
export const CACHE_KEY = 'spectra:css-overrides'; // localStorage pre-paint cache

// The three text sizes, in px. fontsize.js re-exports its SIZES from here.
export const FONT_SIZE_PX = { small: '13px', medium: '15px', large: '17px' };

// The buttons, in the order the Settings panel shows them.
export const OVERRIDE_KEYS = ['light', 'dark', 'small', 'medium', 'large'];

// The colour tokens the colorblind mode swaps, as style-m3b.css has them. The block below and
// the drift test in cssoverrides.test.js both read this, so the two cannot disagree.
export const COLORBLIND_TOKENS = {
  dark: {
    '--t': '#ba7f14',
    '--ct': '#4886fe',
    '--team-a': '#d5e52a',
    '--team-b': '#fec0f7',
    '--success': '#a3fad4',
    '--danger': '#f65b72',
    '--stage-ct': '#5aa9e6',
    '--stage-t': '#e6a35a',
    '--stage-team-a': '#d5e52a',
    '--stage-team-b': '#fec0f7',
    '--stage-success': '#a3fad4',
    '--stage-danger': '#f65b72',
  },
  light: {
    '--t': '#662703',
    '--ct': '#2168f2',
    '--team-a': '#5d7b0f',
    '--team-b': '#462e69',
    '--success': '#09816b',
    '--danger': '#b0123f',
  },
};

// A category is a group of presets of which at most one block may exist: a click
// on one preset removes the others of its category and adds the chosen one. The
// colorblind mode is a category of its own ('on' is its one block).
const CATEGORY = { light: 'theme', dark: 'theme', small: 'size', medium: 'size', large: 'size', on: 'colorblind' };

// The rule bodies. Each block is wrapped in a start/end comment pair that names
// its category and variant, so the block can be found and removed whole.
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
  // The colorblind block mirrors style-m3b.css exactly, so inserting it changes nothing by itself.
  // Both rules have the built-in selectors and specificity, and this sheet comes after it.
  on: [
    ':root[data-colorblind="on"] {',
    ...Object.entries(COLORBLIND_TOKENS.dark).map(([k, v]) => `  ${k}: ${v};`),
    '}',
    ':root[data-theme="light"][data-colorblind="on"] {',
    ...Object.entries(COLORBLIND_TOKENS.light).map(([k, v]) => `  ${k}: ${v};`),
    '}',
  ],
  small: [':root {', `  font-size: ${FONT_SIZE_PX.small} !important;`, '}'],
  medium: [':root {', `  font-size: ${FONT_SIZE_PX.medium} !important;`, '}'],
  large: [':root {', `  font-size: ${FONT_SIZE_PX.large} !important;`, '}'],
};

// The label names of the previous app version's markers. Those blocks have no
// category and no end name of their own, so they are matched by exact text only.
const LEGACY_NAME = { light: 'Light', dark: 'Dark', small: 'Small', medium: 'Medium', large: 'Large' };
// (The colorblind block has no legacy form: it is new in this version.)

const isKey = (key) => Object.prototype.hasOwnProperty.call(BODY, key);

const beginMarker = (key) => `/* Spectra override start (${CATEGORY[key]}: ${key}) */`;
const endMarker = (key) => `/* Spectra override end (${CATEGORY[key]}: ${key}) */`;
const legacyBegin = (key) => `/* Spectra override: ${LEGACY_NAME[key]} */`;
const legacyEnd = (key) => `/* end Spectra override: ${LEGACY_NAME[key]} */`;

// blockText is the full CSS block a button inserts (begin marker, rules, end marker).
export function blockText(key) {
  if (!isKey(key)) throw new Error(`unknown override: ${key}`);
  return [beginMarker(key), ...BODY[key], endMarker(key)].join('\n');
}

// legacyBlockText is the exact block the previous app version inserted. Only this
// text is removed when it is found; an edited copy is left alone.
const legacyBlockText = (key) => [legacyBegin(key), ...BODY[key], legacyEnd(key)].join('\n');

// legacyRegExp matches legacyBlockText(key) with either line ending, so a CRLF
// document still matches its old blocks.
function legacyRegExp(key) {
  const escaped = legacyBlockText(key).replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return new RegExp(escaped.split('\n').join('\\r?\\n'), 'g');
}

// findBlocks returns { start, end } spans (end exclusive) of every block in the
// category, in text order. A new-format block runs from its start marker to its
// end marker, edited or not. A start with no end before the next start of the
// same variant is not a block: it is left alone, so it never swallows the text
// that follows it.
function findBlocks(text, category) {
  const spans = [];
  for (const key of Object.keys(CATEGORY)) {
    if (CATEGORY[key] !== category) continue;
    const begin = beginMarker(key);
    const end = endMarker(key);
    const starts = [];
    for (let s = text.indexOf(begin); s >= 0; s = text.indexOf(begin, s + 1)) starts.push(s);
    starts.forEach((s, i) => {
      const limit = i + 1 < starts.length ? starts[i + 1] : text.length;
      const e = text.indexOf(end, s + begin.length);
      if (e >= 0 && e < limit) spans.push({ start: s, end: e + end.length });
    });
    if (LEGACY_NAME[key]) for (const m of text.matchAll(legacyRegExp(key))) {
      spans.push({ start: m.index, end: m.index + m[0].length });
    }
  }
  return spans.sort((a, b) => a.start - b.start);
}

// wholeLines widens a span to the full lines it sits on, but only when nothing
// but blank space is beside it on those lines. Removing a block then removes its
// own lines and no blank lines are left behind.
function wholeLines(text, span) {
  let { start, end } = span;
  const lineStart = start === 0 ? 0 : text.lastIndexOf('\n', start - 1) + 1;
  if (/^[ \t\r]*$/.test(text.slice(lineStart, start))) start = lineStart;
  const lineEnd = text.indexOf('\n', end);
  const stop = lineEnd < 0 ? text.length : lineEnd;
  if (/^[ \t\r]*$/.test(text.slice(end, stop))) end = lineEnd < 0 ? text.length : lineEnd + 1;
  return { start, end };
}

// applyPreset is the one function every preset button uses: (text, key) -> text.
// It removes every block of the key's category (theme: light, dark; size: small,
// medium, large), current or from the previous version, then adds the chosen
// block. The block goes where the first removed one was, or at the end when
// there was none. Other categories and all user text are left as they are, so
// clicking the active preset again gives the same text, with one copy.
export function applyPreset(text, key) {
  if (!isKey(key)) throw new Error(`unknown override: ${key}`);
  const eol = text.includes('\r\n') ? '\r\n' : '\n';
  const block = blockText(key).split('\n').join(eol);
  const spans = findBlocks(text, CATEGORY[key]).map((s) => wholeLines(text, s));
  if (spans.length === 0) {
    // The colorblind block goes first, so the user's own rules (later in the text) still win.
    if (CATEGORY[key] === 'colorblind') return block + eol + text;
    const lead = text === '' || text.endsWith('\n') ? '' : eol;
    return text + lead + block + eol;
  }
  let out = '';
  let pos = 0;
  spans.forEach((span, i) => {
    out += text.slice(pos, span.start);
    if (i === 0) {
      if (out !== '' && !out.endsWith('\n')) out += eol;
      out += block + eol;
    }
    pos = span.end;
  });
  return out + text.slice(pos);
}

// clearCategory removes every block of a category and adds none. Off uses it for the colorblind
// block; other text is left as it is.
export function clearCategory(text, category) {
  let out = '';
  let pos = 0;
  for (const span of findBlocks(text, category).map((s) => wholeLines(text, s))) {
    out += text.slice(pos, span.start);
    pos = span.end;
  }
  return out + text.slice(pos);
}

// resetText is the cleared override: no rules, the base theme and size only.
export function resetText() {
  return '';
}

// normalizeOverrides maps anything stored (missing, null, wrong-typed) to a string.
export function normalizeOverrides(v) {
  return typeof v === 'string' ? v : '';
}
