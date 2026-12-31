// Generates src/lib/builtins/generated/sources.js: the Svelte source text of
// every compiled builtin panel.
//
// A builtin panel is a .svelte file the bundler compiles. Its source text is
// embedded here so the Component builder can show it, and so an edit of it can
// be checked by the same save gate as a user component. The generator reads
// the registry (builtins/panels.js: BUILTIN_PANELS, its imports and the id
// constants) to map each builtin id to its .svelte file, so the registry stays
// the one place a builtin is declared. Nothing here is hand-maintained.
//
// The embedded text is user-readable, so it ships without our internal
// comments: shipSource() strips every comment (JS, markup and CSS) with the
// Svelte parser's comment positions, then formats the result with the house
// style (src/lib/format/format.js). A svelte-ignore directive is kept: it is
// read by the compiler, not a note.
//
// Run by the build (`npm run build`, `npm run dev`); the output is gitignored.
// Usage: node scripts/gen-builtin-sources.mjs            (writes the module)
// The test suite imports generate() to check the written file is current.
import { readFileSync, writeFileSync, mkdirSync, readdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { parse } from 'svelte/compiler';
import { formatComponentSource } from '../src/lib/format/format.js';

const FRONTEND = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const BUILTINS = join(FRONTEND, 'src', 'lib', 'builtins');
const PANELS_JS = join(BUILTINS, 'panels.js');
export const OUT_FILE = join(BUILTINS, 'generated', 'sources.js');

// panelRegistry parses panels.js into [{id, file}] — the id of each
// BUILTIN_PANELS entry and the .svelte file its component is imported from.
// The shapes it accepts are the ones panels.js uses: `const X = '…'` (exported or
// not) id constants, `import Name from './x.svelte'`, and `KEY: Name,` entries in
// the BUILTIN_PANELS object (KEY a literal or a [CONST] reference).
export function panelRegistry(src) {
  const consts = new Map();
  for (const m of src.matchAll(/(?:export )?const (\w+) = '([^']+)';/g)) consts.set(m[1], m[2]);
  const imports = new Map();
  for (const m of src.matchAll(/import (\w+) from '(\.\/[^']+\.svelte)';/g)) imports.set(m[1], m[2]);
  const start = src.indexOf('export const BUILTIN_PANELS = Object.freeze({');
  if (start < 0) throw new Error('panels.js: BUILTIN_PANELS not found');
  const end = src.indexOf('});', start);
  const body = src.slice(start, end);
  const out = [];
  for (const m of body.matchAll(/^\s*(\[(\w+)\]|'([^']+)'):\s*(\w+),?\s*$/gm)) {
    const id = m[2] ? consts.get(m[2]) : m[3];
    if (!id) throw new Error(`panels.js: no id constant for ${m[2]}`);
    const file = imports.get(m[4]);
    if (!file) throw new Error(`panels.js: ${m[4]} is not imported from a .svelte file`);
    out.push({ id, file });
  }
  if (out.length === 0) throw new Error('panels.js: BUILTIN_PANELS has no entries');
  return out;
}

// A svelte-ignore comment is a compiler directive (it silences a warning for the
// next node), so it stays: removing it would change what the compiler reports.
const isDirective = (text) => /^\s*svelte-ignore\b/.test(text);

// stripComments returns the Svelte source with every comment removed: the JS
// comments the parser found in <script> and in {…} expressions (its root
// `comments` list, which is positioned, so a // or /* inside a string, a regex or
// template text is never one), the <!-- --> comments in the markup, and the CSS
// comments of <style>. Each is cut out by its position, so nothing else moves.
// A block comment that spans lines is replaced by a newline, and any other
// block comment by a space, so tokens on either side never join (ASI safe).
export function stripComments(text) {
  const ast = parse(text, { modern: true });
  const cuts = [];
  const cut = (c, replacement) => {
    if (!isDirective(c.value ?? c.data ?? '')) cuts.push({ start: c.start, end: c.end, replacement });
  };
  const blockCut = (c) => (c.value.includes('\n') ? '\n' : ' ');
  for (const c of ast.comments ?? []) cut(c, c.type === 'Line' ? '' : blockCut(c));
  for (const c of ast.css?.comments ?? []) cut(c, blockCut(c));
  visit(ast.fragment, (n) => {
    if (n.type === 'Comment') cut(n, '');
  });
  let out = '';
  let pos = 0;
  for (const c of cuts.sort((a, b) => a.start - b.start)) {
    out += text.slice(pos, c.start) + c.replacement;
    pos = c.end;
  }
  return out + text.slice(pos);
}

// visit calls fn on every node object under root (a modern-AST subtree).
function visit(root, fn, seen = new Set()) {
  if (!root || typeof root !== 'object' || seen.has(root)) return;
  seen.add(root);
  if (Array.isArray(root)) {
    for (const c of root) visit(c, fn, seen);
    return;
  }
  if (typeof root.type === 'string') fn(root);
  for (const key of Object.keys(root)) visit(root[key], fn, seen);
}

// shipSource is the text a builtin panel ships with: comments stripped, then
// formatted in the house style. Async (prettier).
export async function shipSource(text) {
  return formatComponentSource(stripComments(text));
}

// generate returns the module text for the given frontend root (defaults to
// this checkout). Sources are JSON-encoded string literals, so no template
// escaping is ever needed.
export async function generate(root = FRONTEND) {
  const dir = join(root, 'src', 'lib', 'builtins');
  const reg = panelRegistry(readFileSync(join(dir, 'panels.js'), 'utf8'));
  const lines = [];
  const dirLines = [];
  const idLines = [];
  for (const { id, file } of reg) {
    idLines.push(`  ${JSON.stringify(id)},`);
    const text = await shipSource(readFileSync(resolve(dir, file), 'utf8'));
    lines.push(`  ${JSON.stringify(id)}: ${JSON.stringify(text)},`);
    // The panel's directory, frontend-relative. Built-ins import only spectra/helpers, so
    // this is the compile-cache key that keeps a built-in's compile apart from a user component's.
    const panelDir = 'src/lib/builtins/' + file.replace(/^\.\//, '').replace(/\/[^/]+$/, '');
    dirLines.push(`  ${JSON.stringify(id)}: ${JSON.stringify(panelDir)},`);
  }
  return [
    '// GENERATED by frontend/scripts/gen-builtin-sources.mjs. Do not edit.',
    '// The Svelte source of each compiled builtin panel, keyed by builtin id,',
    '// the directory each source lives in (frontend-relative), and the ids in',
    '// registry order (builtins/panels.js BUILTIN_PANELS).',
    'export const PANEL_IDS = Object.freeze([',
    ...idLines,
    ']);',
    'export const PANEL_SOURCES = Object.freeze({',
    ...lines,
    '});',
    'export const PANEL_DIRS = Object.freeze({',
    ...dirLines,
    '});',
    '',
  ].join('\n');
}

// The built-in heatmap statements are the .sql files in src/heatsql (the Go side embeds the same
// files, so the statement a list read runs and the one the raster shows are one text). This module
// exports them keyed by kind: HEAT_BUILTIN_SQL.
export const HEAT_SQL_OUT_FILE = join(BUILTINS, 'generated', 'heatsql.js');

export function generateHeatSQL(root = FRONTEND) {
  const dir = join(root, '..', 'heatsql');
  const kinds = readdirSync(dir)
    .filter((f) => f.endsWith('.sql'))
    .map((f) => f.slice(0, -'.sql'.length))
    .sort();
  const lines = kinds.map(
    (k) => `  ${JSON.stringify(k)}: ${JSON.stringify(readFileSync(join(dir, k + '.sql'), 'utf8'))},`,
  );
  return [
    '// GENERATED by frontend/scripts/gen-builtin-sources.mjs from src/heatsql/*.sql. Do not edit.',
    'export const HEAT_BUILTIN_SQL = Object.freeze({',
    ...lines,
    '});',
    '',
  ].join('\n');
}

// Run as a script: write the modules.
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  mkdirSync(dirname(OUT_FILE), { recursive: true });
  writeFileSync(OUT_FILE, await generate());
  writeFileSync(HEAT_SQL_OUT_FILE, generateHeatSQL());
  console.log(`gen-builtin-sources: wrote ${OUT_FILE} and ${HEAT_SQL_OUT_FILE}`);
}
