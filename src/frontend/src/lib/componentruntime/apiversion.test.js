import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { COMPONENT_API_VERSION } from './apiversion.js';

// The Go side's constant (plugin.ComponentAPIVersion) must match this one:
// a plugin component's "apiVersion" is checked against both.
test('the component API version agrees with the Go plugin manifest', () => {
  const goSrc = readFileSync(
    new URL('../../../../internal/plugin/manifest.go', import.meta.url),
    'utf8',
  );
  const m = goSrc.match(/const ComponentAPIVersion = (\d+)/);
  assert.ok(m, 'plugin.ComponentAPIVersion not found in manifest.go');
  assert.equal(Number(m[1]), COMPONENT_API_VERSION);
});

test('the component API version is the baseline 1', () => {
  assert.equal(COMPONENT_API_VERSION, 1);
});
