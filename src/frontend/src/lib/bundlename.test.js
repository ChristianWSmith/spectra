// Tests for lib/bundlename.js: the Build-plugin save dialog's default file name.
import test from 'node:test';
import assert from 'node:assert/strict';

import { bundleFileName } from './bundlename.js';

test('bundleFileName is <id>-<version>.json', () => {
  assert.equal(bundleFileName('myplugin', '1.0.0'), 'myplugin-1.0.0.json');
  assert.equal(bundleFileName('my-plugin', ' 2.1 '), 'my-plugin-2.1.json');
});

test('bundleFileName falls back to <id>.json when the version is empty', () => {
  assert.equal(bundleFileName('myplugin', ''), 'myplugin.json');
  assert.equal(bundleFileName('myplugin', '  '), 'myplugin.json');
  assert.equal(bundleFileName('myplugin', undefined), 'myplugin.json');
});

test('bundleFileName keeps the version filesystem-safe', () => {
  assert.equal(bundleFileName('myplugin', '1.0.0/beta 2'), 'myplugin-1.0.0-beta-2.json');
  assert.equal(bundleFileName('myplugin', '../x'), 'myplugin-..-x.json'); // one segment: no separator survives
});

test('bundleFileName uses the manifest name when there is no id', () => {
  assert.equal(bundleFileName('', '1.0.0'), 'spectra-plugin-1.0.0.json');
  assert.equal(bundleFileName(undefined, ''), 'spectra-plugin.json');
});
