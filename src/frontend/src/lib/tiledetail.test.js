// tiledetail.test.js — the render resolution and the export note are cached reads: a saved choice must
// show at once in the next read (the dialog reopened, the export note), so setTileDetail drops the cache.
// Run: node --test src/lib/tiledetail.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { installBindingStubs } from '../../test/install-binding-stubs.mjs';
installBindingStubs();
const bindings = await import('../../test/stubs/bindings.mjs');
const { getTileDetail, setTileDetail, tileDetailNote } = await import('./services.js');
const MP = bindings.MapPackService;

test('a saved resolution is read back at once, not from the cache', async () => {
  let backend = 'fhd';
  MP.TileDetail = async () => backend;
  MP.SetTileDetail = async (key) => {
    backend = key;
  };
  assert.equal(await getTileDetail(), 'fhd');
  await setTileDetail('qhd');
  assert.equal(await getTileDetail(), 'qhd', 'the cached value is dropped by the save');
});

test('the export note is read again after a saved resolution', async () => {
  let note = 'a';
  MP.TileDetailNote = async () => note;
  MP.SetTileDetail = async () => {};
  assert.equal(await tileDetailNote('de_dust2', 'fhd'), 'a');
  note = 'b';
  await setTileDetail('uhd4k');
  assert.equal(await tileDetailNote('de_dust2', 'fhd'), 'b', 'the cached note is dropped by the save');
});
