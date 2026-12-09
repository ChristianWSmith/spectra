// shared.test.js — the pending presentation of a progressive panel (CareerPanel): a cell whose read has
// not arrived is the pending marker, never the dash (a true no-data) and never a chip. Once the read
// arrives, the cell is the read's own presentation.
//
// Run: node --test src/lib/builtins/profile/shared.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { installEsmDirHook } from '../../test/esm-dir-hook.mjs';
import { installRuneModuleHook } from '../../test/rune-module-hook.mjs';

// shared.js reaches the services (the bindings directory) and runes; the same stubs builtinhelpers.test.js uses.
installEsmDirHook();
installRuneModuleHook();
const stub = (name) => new URL(`../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});
const { pendingCell, awaitedCell, readCell, percentCell, resultLetter } = await import('./builtins/profile/shared.js');
const S = await import('./strings/index.js');

const def = { name: 'career_kpr', title: 'Kills per round', format: 'float2' };
const pct = { name: 'career_kast', title: 'KAST%', format: 'percent' };

test('pendingCell is the pending marker, labelled from the strings', () => {
  const p = pendingCell();
  assert.equal(p.kind, 'pending');
  assert.equal(p.label, S.profiles.p1PendingLabel);
  assert.notEqual(p.label, '');
});

test('resultLetter is W for a win and L for a loss', () => {
  assert.equal(resultLetter(true), S.profiles.winLetter);
  assert.equal(resultLetter(false), S.profiles.lossLetter);
});

test('awaitedCell: a read not yet in the Map is pending, not the dash or a chip', () => {
  const reads = new Map();
  assert.equal(awaitedCell(reads, 'career_kpr', def, new Map(), readCell).kind, 'pending');
  assert.equal(awaitedCell(reads, 'career_kast', pct, new Map(), percentCell).kind, 'pending');
});

test('awaitedCell: an arrived fresh read is its value', () => {
  const reads = new Map([['career_kpr', { state: 'fresh', value: 0.75, rows: [] }]]);
  const c = awaitedCell(reads, 'career_kpr', def, new Map(), readCell);
  assert.equal(c.kind, 'value');
  assert.equal(c.value, 0.75);
});

test('awaitedCell: an arrived read with no value is the dash (a true no-data), not pending', () => {
  const reads = new Map([['career_kpr', { state: 'no-data', value: null, rows: [] }]]);
  assert.equal(awaitedCell(reads, 'career_kpr', def, new Map(), readCell).kind, 'nodata');
});

test('awaitedCell: an arrived failed read is the failed (red dot) cell, never a chip', () => {
  const reads = new Map([['career_kpr', { state: 'failed', error: 'boom', value: null, rows: [] }]]);
  const c = awaitedCell(reads, 'career_kpr', def, new Map(), readCell);
  assert.equal(c.kind, 'failed');
  assert.ok(c.title, 'the red dot carries its state title');
});

test('awaitedCell: a percent read arrives scaled to the 0..100 ring value', () => {
  const reads = new Map([['career_kast', { state: 'fresh', value: 0.7, rows: [] }]]);
  const c = awaitedCell(reads, 'career_kast', pct, new Map(), percentCell);
  assert.equal(c.kind, 'value');
  assert.ok(Math.abs(c.value - 70) < 1e-9, String(c.value));
});
