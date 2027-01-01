// libstatuscol.test.js — the Library status column keeps ONE size in every state
// (owner, 2026-12-31: every Library row the same height, the column the same width,
// whatever the state; the chip stays, the text fits inside it).
//
// What this pins (static, from the sources):
//   1. StatusChip's stacked branch is the status chip (class "chip status chip-stack")
//      holding two lines: .chip-stack-word (the stage or status word) and
//      .chip-stack-bar (the bar and the percent). No second text line below the chip.
//   2. The chip's CSS fixes its width (.chip.chip-stack) and its lines (nowrap, one
//      line-height, fixed line height, the word clipped, never wrapped).
//   3. The status column's reserved width is the chip width plus the cell's 12px
//      inline padding, so the column never differs from the chip.
//   4. Every status branch in the Library match table renders a stacked StatusChip.
// The measured heights and widths (headless Chromium, real style.css, 13/15/17px)
// are recorded in the commit message, not pinned here.
//
// Run: node --test src/lib/libstatuscol.test.js   (from frontend/)

import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const LIB = path.dirname(fileURLToPath(import.meta.url));
const FRONT = path.resolve(LIB, '../..');
const read = (rel) => readFileSync(path.join(FRONT, rel), 'utf8');

// The body of one CSS rule whose selector is exactly `selector` (no nested braces).
function ruleBody(css, selector) {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const m = css.match(new RegExp(`(?:^|\\n)${escaped} \\{([^}]*)\\}`));
  assert.ok(m, `rule "${selector}" exists`);
  return m[1];
}

test('StatusChip stacked mode is the chip with two lines inside it, not a chip plus a detail line', () => {
  const src = read('src/lib/components/StatusChip.svelte');
  const start = src.indexOf('{:else if stacked}');
  const end = src.indexOf('{:else}\n  <span class="chip status {palette}" title={tip}>');
  assert.ok(start > 0 && end > start, 'the stacked branch is found');
  const branch = src.slice(start, end);
  assert.match(branch, /class=\{\["chip status chip-stack", palette, \{ 'no-bar': !barShown \}\]\} title=\{tip\}>/);
  assert.match(branch, /<span class="chip-stack-word">\{stackWord\}<\/span>/);
  assert.match(branch, /<span class="chip-stack-bar">/);
  assert.doesNotMatch(branch, /chip-detail/, 'the stacked chip has no detail line below it');
  assert.doesNotMatch(branch, /chip-stack-detail/);
});

test('the stacked chip word is the stage when there is one (a queued stage is not one), else the status word', () => {
  const src = read('src/lib/components/StatusChip.svelte');
  assert.match(src, /let stackWord = \$derived\(stageKey && stageKey !== 'queued' \? stageText : LABELS\[status\] \|\| status\);/);
});

test('CSS: the stacked chip has one fixed width and two fixed-height nowrap lines', () => {
  const css = read('public/style.css');
  const chip = ruleBody(css, '.chip.chip-stack');
  assert.match(chip, /width: 7\.75rem;/, 'the chip has one fixed width');
  assert.match(chip, /line-height: 1;/);
  assert.match(chip, /overflow: hidden;/, 'a line that is too long is clipped, never wrapped');
  assert.match(chip, /flex-direction: column;/, 'the two lines stack');
  const lines = ruleBody(css, '.chip-stack-word,\n.chip-stack-bar');
  assert.match(lines, /height: 1em;/, 'each line has one fixed height');
  const word = ruleBody(css, '.chip-stack-word');
  assert.match(word, /white-space: nowrap;/);
  assert.match(word, /text-overflow: ellipsis;/);
});

test('CSS: the status column reserves exactly the chip width plus the cell padding', () => {
  const css = read('public/style.css');
  const col = ruleBody(css, '.view .data-table .lib-status-col');
  assert.match(col, /min-width: calc\(7\.75rem \+ 12px\);/);
});

test('the match table status cell renders a stacked StatusChip in every branch', () => {
  const src = read('src/lib/views/Library.svelte');
  // The match table's row is the first status cell; the import-directory table's
  // cell is its own plain "not imported" chip, sized by the same reserved column.
  const cell = src.split('<td class="lib-status-col">')[1].split('</td>')[0];
  const chips = cell.match(/<StatusChip[\s\S]*?\/>/g) || [];
  assert.equal(chips.length, 4, 'queued/parsing, parsing, failed and ready branches');
  for (const c of chips) assert.match(c, /\bstacked\b/, `StatusChip is stacked: ${c.slice(0, 60)}`);
});

test('StatusChip stacked: the bar line is rendered only while a bar shows; otherwise the chip is marked no-bar', () => {
  const src = read('src/lib/components/StatusChip.svelte');
  assert.match(src, /let barShown = \$derived\(pct != null && status !== 'ready' && status !== 'failed'\);/);
  const start = src.indexOf('{:else if stacked}');
  const end = src.indexOf('{:else}\n  <span class="chip status {palette}" title={tip}>');
  const branch = src.slice(start, end);
  assert.match(branch, /class=\{\["chip status chip-stack", palette, \{ 'no-bar': !barShown \}\]\} title=\{tip\}>/);
  assert.match(branch, /\{#if barShown\}\s*<span class="chip-stack-bar">/, 'the bar line is only drawn with a bar');
});

test('CSS: a no-bar stacked label fills the chip height (two lines) and is centred both ways', () => {
  const css = read('public/style.css');
  const label = ruleBody(css, '.chip.chip-stack.no-bar .chip-stack-word');
  assert.match(label, /height: 2em;/, 'the label is as tall as the two lines a bar state has');
  assert.match(label, /justify-content: center;/);
  assert.match(label, /text-align: center;/);
});
