// Tests for test/copy-closure.mjs — the cache a DOM driver mounts from must hold the
// CURRENT src/lib sources, never a copy an earlier run left behind. A module planted in the
// driver's folder (an old copy) must be replaced, and a sibling driver's folder must survive.
// Run from src/frontend: node --test test/copy-closure.test.mjs
import test from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { completeClosure, freshCache } from './copy-closure.mjs';

const OWN = 'copy-closure-selftest';
const SIBLING = 'copy-closure-sibling';
const current = readFileSync(join('src/lib', 'heatkinds.js'), 'utf8');

function plant(name, file, text) {
  mkdirSync(join('.dom-cache', name), { recursive: true });
  writeFileSync(join('.dom-cache', name, file), text);
}

test.beforeEach(() => {
  rmSync(join('.dom-cache', OWN), { recursive: true, force: true });
  rmSync(join('.dom-cache', SIBLING), { recursive: true, force: true });
});
test.after(() => {
  rmSync(join('.dom-cache', OWN), { recursive: true, force: true });
  rmSync(join('.dom-cache', SIBLING), { recursive: true, force: true });
});

test('an old copy planted by an earlier run is replaced by the current source', () => {
  plant(OWN, 'heatkinds.js', '// OLD COPY from an earlier run\n');
  plant(OWN, 'hand.js', "import './heatkinds.js';\nexport const hand = 'HAND';\n");
  const dir = freshCache(OWN);
  // The driver writes its own files after freshCache, as every harness does.
  writeFileSync(join(dir, 'hand.js'), "import './heatkinds.js';\nexport const hand = 'HAND';\n");
  completeClosure({ dir });
  const got = readFileSync(join(dir, 'heatkinds.js'), 'utf8');
  assert.equal(got, current);
  assert.ok(!got.includes('OLD COPY'));
  // A file the driver wrote by hand is never overwritten.
  assert.equal(readFileSync(join(dir, 'hand.js'), 'utf8'), "import './heatkinds.js';\nexport const hand = 'HAND';\n");
});

test('freshCache touches only its own folder', () => {
  plant(OWN, 'stale.js', 'old');
  plant(SIBLING, 'keep.js', 'keep');
  freshCache(OWN);
  assert.ok(existsSync(join('.dom-cache', OWN)));
  assert.ok(!existsSync(join('.dom-cache', OWN, 'stale.js')));
  assert.equal(readFileSync(join('.dom-cache', SIBLING, 'keep.js'), 'utf8'), 'keep');
});

test('freshCache rejects a name that could reach outside .dom-cache', () => {
  assert.throws(() => freshCache('../src'), /bad cache name/);
  assert.throws(() => freshCache('a/b'), /bad cache name/);
});
