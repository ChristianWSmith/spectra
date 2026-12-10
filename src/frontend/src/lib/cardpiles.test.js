// cardpiles.test.js — every card pile carries its required heading.
// CardPile's `label` prop is required and renders as the pile's own centred
// heading (lib/components/CardPile.svelte), so a call site that omits `label=`
// would draw an empty heading above its cards. This scans every <CardPile …>
// opening tag in the checkout's Svelte sources and fails one without a label.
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

test('every CardPile call site passes the required label', () => {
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
  const missing = sites.filter((s) => !/\blabel\s*=/.test(s.tag)).map((s) => `${s.rel}:${s.line}`);
  assert.deepEqual(
    missing,
    [],
    'CardPile label is required (it renders as the pile heading) — give every pile a heading:\n  ' + missing.join('\n  '),
  );
});
