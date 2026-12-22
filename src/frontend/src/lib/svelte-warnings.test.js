// Guard for the svelte warning gate (svelte.config.js onwarn): the two components below
// must compile with no state_referenced_locally (fatal in the dev build) and no
// css_unused_selector warning. Compiles the real source files with the same runes mode
// the build uses.
//
// Run: node --test src/lib/svelte-warnings.test.js   (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { compile } from 'svelte/compiler';

const SRC = path.resolve(path.dirname(fileURLToPath(import.meta.url)));

const FILES = [
  'components/InfoPopover.svelte',
  'views/UtilityLibrary.svelte',
];

const GATED = new Set(['state_referenced_locally', 'css_unused_selector']);

for (const rel of FILES) {
  test(`${rel} compiles with no gated svelte warnings`, () => {
    const file = path.join(SRC, rel);
    const source = readFileSync(file, 'utf8');
    const { warnings } = compile(source, {
      filename: file,
      runes: true,
      generate: 'client',
    });
    const hits = warnings
      .filter((w) => GATED.has(w.code))
      .map((w) => `${w.code}: ${w.message} (line ${w.start?.line ?? '?'})`);
    assert.deepEqual(hits, []);
  });
}
