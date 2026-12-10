// Tests for the builtin source generator: comment stripping is positional (a
// comment-looking run inside a string, regex or template text is kept), and the
// shipped text parses to the same code as the file it came from.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { parse } from 'svelte/compiler';
import { stripComments, shipSource, panelRegistry } from './gen-builtin-sources.mjs';

const HERE = dirname(fileURLToPath(import.meta.url));
const BUILTINS = join(HERE, '..', 'src', 'lib', 'builtins');

// fixture wraps a script body in a .svelte component.
const fixture = (script, markup = '') => `<script>\n${script}\n</script>\n${markup}`;

// allComments lists every comment the parser sees in a .svelte text.
function allComments(text) {
  const ast = parse(text, { modern: true });
  const found = [...(ast.comments ?? []), ...(ast.css?.comments ?? [])];
  visit(ast.fragment, (n) => {
    if (n.type === 'Comment') found.push(n);
  });
  return found;
}

// COMMENT_KEYS are where the parser attaches JS comments to ESTree nodes.
const COMMENT_KEYS = ['comments', 'leadingComments', 'trailingComments', 'innerComments'];

// visit calls fn on every node object under root.
function visit(root, fn, seen = new Set()) {
  if (!root || typeof root !== 'object' || seen.has(root)) return;
  seen.add(root);
  if (Array.isArray(root)) {
    for (const c of root) visit(c, fn, seen);
    return;
  }
  if (typeof root.type === 'string') fn(root);
  for (const key of Object.keys(root)) {
    if (!COMMENT_KEYS.includes(key)) visit(root[key], fn, seen);
  }
}

// norm drops positions, raw quoting and comments: what the code means, for the
// comparison of a file with its shipped text.
function norm(node) {
  if (Array.isArray(node)) return node.map(norm);
  if (!node || typeof node !== 'object') return node;
  const out = {};
  for (const [k, v] of Object.entries(node)) {
    if (['start', 'end', 'loc', 'range', 'raw', 'metadata', ...COMMENT_KEYS].includes(k)) continue;
    out[k] = norm(v);
  }
  return out;
}

// meaning is the code of a .svelte text: its script ASTs and the sequence of its
// element and expression nodes (text whitespace and comments are not code).
function meaning(text) {
  const ast = parse(text, { modern: true });
  const nodes = [];
  visit(ast.fragment, (n) => {
    if (n.type !== 'Text' && n.type !== 'Comment') nodes.push(`${n.type}:${n.name ?? ''}`);
  });
  return JSON.stringify({
    module: ast.module ? norm(ast.module.content) : null,
    instance: ast.instance ? norm(ast.instance.content) : null,
    nodes,
  });
}

test('a line comment is removed', () => {
  const out = stripComments(fixture('  // internal note\n  const a = 1;'));
  assert.ok(!out.includes('internal note'));
  assert.ok(out.includes('const a = 1;'));
});

test('a block comment is removed', () => {
  const out = stripComments(fixture('  /* internal note */\n  const a = 1;'));
  assert.ok(!out.includes('internal note'));
  assert.ok(out.includes('const a = 1;'));
});

test('a // inside a string literal is kept', () => {
  const out = stripComments(fixture("  const u = 'http://example.test/a /* x */';"));
  assert.ok(out.includes("'http://example.test/a /* x */'"));
});

test('a // inside a regex literal is kept', () => {
  const out = stripComments(fixture('  const r = /\\/\\/x/g;'));
  assert.ok(out.includes('/\\/\\/x/g'));
});

test('a comment-like run in template text is kept, one in ${} is removed', () => {
  const out = stripComments(fixture('  const t = `a // kept /* kept */ ${/* gone */ 1}`;'));
  assert.ok(out.includes('`a // kept /* kept */ ${'), out);
  assert.ok(!out.includes('gone'), out);
  assert.ok(out.includes('1}`;'), out);
});

test('a markup comment is removed', () => {
  const out = stripComments(fixture('', '<div>a<!-- gone --><span>{/* gone too */ 1}</span></div>\n'));
  assert.ok(!out.includes('gone'), out);
  assert.ok(out.includes('<span>'));
});

test('a svelte-ignore directive is kept', () => {
  const out = stripComments(fixture('  // svelte-ignore state_referenced_locally\n  let x = $state(1);'));
  assert.ok(out.includes('svelte-ignore state_referenced_locally'));
});

test('a css comment is removed and a css string holding /* is kept', () => {
  const out = stripComments('<style>/* gone */ a[title="/* kept */"] { color: red; }</style>\n');
  assert.ok(!out.includes('gone'), out);
  assert.ok(out.includes('"/* kept */"'), out);
});

test('a block comment between tokens does not join them', () => {
  const out = stripComments(fixture('  const a = 1/* x */;\n  const b = a/*\n*/+1;'));
  assert.ok(!out.includes('/*'), out);
  assert.equal(meaning(out), meaning(fixture('  const a = 1;\n  const b = a+1;')));
});

test('shipSource output has no comments, parses, and means what the file means', async () => {
  const src = fixture(
    '  // note\n  import { x } from "y";\n  /* block */\n  let s = $state(0);\n  const r = /\\/\\/x/;',
    '<!-- markup note -->\n<p>{/* in */ s}</p>\n',
  );
  const shipped = await shipSource(src);
  assert.deepEqual(allComments(shipped), []);
  assert.equal(meaning(shipped), meaning(src));
  assert.equal(await shipSource(shipped), shipped, 'idempotent');
});

test('every registered builtin ships without internal comments and means what its file means', async () => {
  const reg = panelRegistry(readFileSync(join(BUILTINS, 'panels.js'), 'utf8'));
  assert.equal(reg.length, 52);
  for (const { id, file } of reg) {
    const src = readFileSync(join(BUILTINS, file), 'utf8');
    const shipped = await shipSource(src);
    for (const c of allComments(shipped)) {
      assert.ok(/^\s*svelte-ignore\b/.test(c.value ?? c.data ?? ''), `${id}: comment left: ${c.value ?? c.data}`);
    }
    assert.equal(meaning(shipped), meaning(src), `${id}: shipped source changed its code`);
  }
});
