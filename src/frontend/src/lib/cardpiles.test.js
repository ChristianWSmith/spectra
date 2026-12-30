// cardpiles.test.js — who a card pile's heading belongs to.
// CardPile's `label` prop is the pile's own centred heading (lib/components
// CardPile.svelte). It is OPTIONAL: an absent `label` draws no empty row, and a
// pile whose tab or sub-tab already names it may draw none of its own — the nav
// label is then the one spelling. Drawing one there is not a violation either:
// the owner requires a card pile to carry its heading (2026-12-12), so the aim
// piles and the openings pile pass the very string their sub-tab spells.
//
// This scans every <CardPile …> opening tag in the checkout's Svelte sources
// and pins BOTH halves: the piles that carry no heading are exactly the ones
// their nav already names (so a blanket strip fails), and most piles still
// name themselves (so the scan cannot pass on an empty or rewritten walk).
// Run: node --test src/lib/cardpiles.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

// Repo module root (…/src/) — every path below is relative to it.
const SRC = fileURLToPath(new URL('../../../', import.meta.url));
// The sources: Svelte files only, never a dependency or a build cache.
const IGNORE = new Set(['node_modules', 'bindings', 'dist', '.dom-cache']);

// The piles that draw no heading of their own, because the tab or sub-tab
// they mount under already carries that exact name (Match → Overview's Top
// players keeps its heading: no nav label says "Top players"). Identified by
// file and hook class, not line number, so an edit above a pile does not
// churn this list. A new unlabelled pile fails here until it is named or its
// nav label is shown to carry the name. The aim piles and the openings pile
// LEFT this list on 2026-12-12, when the owner required every card pile to
// carry its heading: they pass their sub-tab's own string instead.
const NAV_NAMED = [
  'frontend/src/lib/builtins/profile/RecordsPanel.svelte [prof-records]',
  'frontend/src/lib/builtins/profile/TradesPanel.svelte [prof-trades]',
  // The Communication tabs (Profile and Map) are single-panel tabs named "Communication" in their nav.
  'frontend/src/lib/builtins/profile/ProfileComms.svelte [prof-comms-cards]',
  'frontend/src/lib/builtins/map/MapComms.svelte [map-comms-cards]',
];

function walk(dir, out = []) {
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    if (IGNORE.has(e.name) || e.name.startsWith('.')) continue;
    const p = path.join(dir, e.name);
    if (e.isDirectory()) walk(p, out);
    else if (e.name.endsWith('.svelte')) out.push(p);
  }
  return out;
}

// openingTag returns the text of the <CardPile …> tag starting at `from`:
// up to the `>` that closes it, with braces and quotes tracked so an
// expression or a string inside an attribute cannot end the tag early.
function openingTag(src, from) {
  let depth = 0;
  let quote = '';
  for (let i = from; i < src.length; i++) {
    const c = src[i];
    if (quote) {
      if (c === quote && src[i - 1] !== '\\') quote = '';
      continue;
    }
    if (c === "'" || c === '"' || c === '`') {
      quote = c;
      continue;
    }
    if (c === '{') depth++;
    else if (c === '}') depth--;
    else if (depth === 0 && (c === '>' || (c === '/' && src[i + 1] === '>'))) return src.slice(from, i + (c === '/' ? 2 : 1));
  }
  return src.slice(from);
}

test('a card pile that draws no heading is one its tab or sub-tab already names', () => {
  const files = walk(SRC);
  assert.ok(files.length > 30, `walked only ${files.length} Svelte files — the scan is broken`);
  const sites = [];
  for (const f of files) {
    const src = readFileSync(f, 'utf8');
    for (let at = src.indexOf('<CardPile'); at >= 0; at = src.indexOf('<CardPile', at + 1)) {
      const rel = path.relative(SRC, f).split(path.sep).join('/');
      sites.push({ rel, line: src.slice(0, at).split('\n').length, tag: openingTag(src, at) });
    }
  }
  // Anti-vacuity: the pile-bearing panels are the builtin views (map, match,
  // profile, economy), so a walk that finds a handful of them is broken.
  assert.ok(sites.length >= 15, `found only ${sites.length} <CardPile call sites — the scan is broken`);
  const labelled = sites.filter((s) => /\blabel\s*=/.test(s.tag));
  // A blanket strip (or a CardPile whose label prop was dropped by a rename)
  // must not pass: most piles still name themselves.
  assert.ok(
    labelled.length >= 10,
    `only ${labelled.length} of ${sites.length} piles carry a label — a pile no tab or sub-tab names must still draw its heading`,
  );
  const idOf = (s) => `${s.rel} [${( /\bcls="([^"]*)"/.exec(s.tag) || [, '(no cls)'] )[1]}]`;
  const unlabelled = sites.filter((s) => !/\blabel\s*=/.test(s.tag)).map(idOf).sort();
  assert.deepEqual(
    unlabelled,
    [...NAV_NAMED].sort(),
    'a pile heading is dropped only where the tab/sub-tab already carries that exact name — fix the pile or the nav label, not both:\n  ' +
      unlabelled.join('\n  '),
  );
});
