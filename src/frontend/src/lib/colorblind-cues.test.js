// Colorblind mode non-colour cues (public/style-m3b.css, the last section): every rule there
// must be scoped to :root[data-colorblind="on"] so the mode-off pixels do not change, and the
// status-dot shapes are pinned by name. Run: node --test src/lib/colorblind-cues.test.js  (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { teamBarItemStyle } from './chartcolors.js';

const css = readFileSync(new URL('../../public/style-m3b.css', import.meta.url), 'utf8');
const marker = '=== Colorblind mode: non-colour cues';
const start = css.indexOf(marker);
// The section's rules: everything after the labelled header comment.
const rulesFrom = css.indexOf('*/', start) + 2;

test('the cues section exists at the end of style-m3b.css', () => {
  assert.ok(start > 0, 'labelled section present');
});

test('every selector in the cues section is scoped to data-colorblind="on"', () => {
  const body = css.slice(rulesFrom).replace(/\/\*[\s\S]*?\*\//g, '');
  const rules = [...body.matchAll(/([^{}]+)\{/g)].map((m) => m[1].trim()).filter(Boolean);
  assert.ok(rules.length > 0, 'the section has rules');
  for (const sel of rules) {
    for (const part of sel.split(',')) {
      assert.match(part.trim(), /^:root\[data-colorblind="on"\]/, `unscoped selector: ${part.trim()}`);
    }
  }
});

test('status dots: no data is a ring, failed a square, n/a a dash; pending keeps its round fill', () => {
  const section = css.slice(rulesFrom);
  assert.match(section, /:root\[data-colorblind="on"\] \.pending-dot-nodata \{[^}]*border: 2px solid var\(--nodata\)/);
  assert.match(section, /:root\[data-colorblind="on"\] \.pending-dot-failed \{[^}]*border-radius: 0/);
  assert.match(section, /:root\[data-colorblind="on"\] \.pending-dot-na \{[^}]*linear-gradient/);
  assert.doesNotMatch(section, /pending-dot\s*\{/, 'pending dot is not restyled');
});

// Light-theme chip contrast, computed from the light token block in style-m3b.css. A chip's fill is
// its rgba(0,0,0,.04) over the surface, so the worst case is checked over #ffffff, #f8f8f8 and #f0f0f0.
const m3a = readFileSync(new URL('../../public/style-m3a.css', import.meta.url), 'utf8');
function lightTokens() {
  const block = css.match(/:root\[data-theme="light"\] \{([\s\S]*?)\n\}/)[1];
  const out = {};
  for (const m of block.matchAll(/(--chip-[\w-]+):\s*(#[0-9a-f]{6});/gi)) out[m[1]] = m[2];
  return out;
}
function lum(hex) {
  const c = [1, 3, 5]
    .map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
    .map((v) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
}
function ratio(a, b) {
  const [hi, lo] = [lum(a), lum(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}
// The chip fill: rgba(0,0,0,.04) over the surface.
function chipFill(surface) {
  const v = Math.round(parseInt(surface.slice(1, 3), 16) * 0.96).toString(16).padStart(2, '0');
  return `#${v}${v}${v}`;
}
const SURFACES = ['#ffffff', '#f8f8f8', '#f0f0f0'];
const worst = (hex) => Math.min(...SURFACES.map((s) => ratio(hex, chipFill(s))));

test('every light chip token reaches 4.5:1 on the chip fill (worst surface)', () => {
  const tokens = lightTokens();
  assert.ok(Object.keys(tokens).length >= 15, 'the light chip tokens are present');
  for (const [name, hex] of Object.entries(tokens)) {
    assert.ok(worst(hex) >= 4.5, `${name} ${hex} is ${worst(hex).toFixed(2)}:1`);
  }
});

test('light borders are opaque tokens, so the 3:1 border minimum follows from the text bar', () => {
  // A 50%-alpha border would fail 3:1 on the light panel; the light overrides use the token itself.
  assert.match(css, /\[data-theme="light"\] \.econ-cls\.force,\n\[data-theme="light"\] \.cmp-class\.force \{\n  border-color: var\(--chip-force\);/);
});

test('dark chip tokens keep the dark values the chips showed before the light fix', () => {
  const dark = m3a.match(/:root \{\n  --chip-amber[\s\S]*?\n\}/)[0];
  assert.match(dark, /--chip-force: #e8833a;/);
  assert.match(dark, /--chip-pistol: #f2c94c;/);
  assert.match(dark, /--chip-flash: #f2e14c;/);
  assert.match(dark, /--chip-amber: var\(--warn\);/);
  assert.match(dark, /--chip-full: #e6e6e6;/);
});

test('scrub markers: plant is a square and detonation/defuse a diamond; the kill dot is kept', () => {
  const section = css.slice(rulesFrom);
  assert.match(section, /:root\[data-colorblind="on"\] \.scrub-marker\.plant \{[^}]*border-radius: 0/);
  assert.match(section, /:root\[data-colorblind="on"\] \.scrub-marker\.det \{[^}]*clip-path: polygon\(50% 0, 100% 50%, 50% 100%, 0 50%\)/);
  assert.doesNotMatch(section, /scrub-marker\.kill/, 'kill keeps the round dot');
});

test('selected rows carry a solid left accent bar in the mode (inset shadow, no layout)', () => {
  const section = css.slice(rulesFrom);
  for (const sel of ['.lm-row.active', '.cb-row.active']) {
    assert.ok(section.includes(`:root[data-colorblind="on"] ${sel},`) || section.includes(`:root[data-colorblind="on"] ${sel} {`), sel);
  }
  assert.match(section, /:root\[data-colorblind="on"\] \.data-table tbody tr\.active > td:first-child \{\s*box-shadow: inset 3px 0 0 var\(--accent\)/);
});

// The ECharts bar style: mode off the team bar is the plain colour (the option is unchanged); mode on
// the team-b bar carries a stripe decal over its colour.
test('mode-off ECharts team bars keep the plain itemStyle (the option is unchanged)', () => {
  assert.deepEqual(teamBarItemStyle('#fec0f7'), { color: '#fec0f7' });
  assert.deepEqual(teamBarItemStyle('#fec0f7', null), { color: '#fec0f7' });
});
test('mode-on team-b bars are striped: a decal over the team colour, pattern fill for the SVG renderer', () => {
  const st = teamBarItemStyle('#fec0f7', '#181818');
  assert.equal(st.color, '#fec0f7');
  assert.equal(st.decal.backgroundColor, '#fec0f7');
  assert.equal(st.decal.color, '#181818');
  assert.equal(st.decal.symbol, 'line');
  assert.deepEqual(st.decal.dashArrayX, [6, 4]);
});

test('team-b bars and round-cut ribbon cells carry a stripe in the mode; the legend is mode-only', () => {
  const section = css.slice(rulesFrom);
  assert.match(section, /:root\[data-colorblind="on"\] \.pair-fill\.team-b \{[^}]*repeating-linear-gradient/);
  assert.match(section, /:root\[data-colorblind="on"\] button\.rcut\.rcut-team-b::before \{[^}]*repeating-linear-gradient/);
  assert.match(section, /:root\[data-colorblind="on"\] \.util-legend \{/);
});
test('the W/L strip letters take the page background in the mode (4.5:1 on the bright fills)', () => {
  const section = css.slice(rulesFrom);
  assert.match(section, /:root\[data-colorblind="on"\] \.prof-strip-cell\.win,\s*:root\[data-colorblind="on"\] \.prof-strip-cell\.loss \{\s*color: var\(--bg\)/);
});

test('body-text links are underlined in the mode (colour alone does not mark a link)', () => {
  const section = css.slice(rulesFrom);
  assert.match(section, /:root\[data-colorblind="on"\] \.doc-content a \{\s*text-decoration: underline/);
});
