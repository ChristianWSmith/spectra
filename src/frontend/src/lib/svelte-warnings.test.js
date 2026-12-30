// Guard for the svelte warning gate: every .svelte file under src/ and test/ must compile
// with zero compiler warnings, of any code. The build (svelte.config.js onwarn) fails on
// the same warnings, so this test and the build agree; a new warning in any file fails
// both. Compiles the real sources with the same options the build uses (runes mode,
// client output). A deliberate exception goes in the onwarn allowlist of svelte.config.js,
// never here.
//
// Run: node --test src/lib/svelte-warnings.test.js   (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { compile } from 'svelte/compiler';

const FRONTEND = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');

function svelteFiles(dir, out = []) {
  for (const ent of readdirSync(dir, { withFileTypes: true })) {
    if (ent.name === 'node_modules') continue;
    const p = path.join(dir, ent.name);
    if (ent.isDirectory()) svelteFiles(p, out);
    else if (ent.name.endsWith('.svelte')) out.push(p);
  }
  return out;
}

const FILES = [...svelteFiles(path.join(FRONTEND, 'src')), ...svelteFiles(path.join(FRONTEND, 'test'))];

test('every .svelte file under src/ and test/ compiles with zero warnings', () => {
  assert.ok(FILES.length > 100, `expected the whole component tree, found ${FILES.length} files`);
  const hits = [];
  for (const file of FILES) {
    const source = readFileSync(file, 'utf8');
    let warnings;
    try {
      ({ warnings } = compile(source, { filename: file, runes: true, generate: 'client' }));
    } catch (err) {
      hits.push(`${path.relative(FRONTEND, file)}: compile error: ${err.message.split('\n')[0]}`);
      continue;
    }
    for (const w of warnings) {
      hits.push(`${path.relative(FRONTEND, file)}:${w.start?.line ?? '?'} ${w.code}: ${w.message.split('\n')[0]}`);
    }
  }
  assert.deepEqual(hits, []);
});
