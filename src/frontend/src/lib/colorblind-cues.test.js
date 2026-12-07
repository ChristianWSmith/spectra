// Colorblind mode non-colour cues (public/style-m3b.css, the last section): every rule there
// must be scoped to :root[data-colorblind="on"] so the mode-off pixels do not change, and the
// status-dot shapes are pinned by name. Run: node --test src/lib/colorblind-cues.test.js  (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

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
