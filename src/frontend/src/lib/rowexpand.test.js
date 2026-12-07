// Tests for lib/rowexpand.js — THE expanded-row-at-a-time mechanism: the
// default one-at-a-time rule, the `multiple` override, the route seed, and the
// purity the Svelte host relies on (a new array every time, the input never
// mutated — the caller assigns the result to its own $state).
// Run: node --test src/lib/rowexpand.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { toggleExpanded, seedExpanded } from './rowexpand.js';

const rows = [1, 2, 3];

test('toggleExpanded: default is ONE row at a time', () => {
  let open = toggleExpanded([], 1);
  assert.deepEqual(open, [1]);
  // Expanding another row collapses the first (the blanket rule).
  open = toggleExpanded(open, 2);
  assert.deepEqual(open, [2]);
  // Collapsing the open row closes everything.
  assert.deepEqual(toggleExpanded(open, 2), []);
  // A double toggle of a closed row never accumulates.
  assert.deepEqual(toggleExpanded(toggleExpanded([], 3), 1), [1]);
});

test('toggleExpanded: multiple:true keeps the other rows open', () => {
  let open = [];
  open = toggleExpanded(open, 1, { multiple: true });
  open = toggleExpanded(open, 2, { multiple: true });
  assert.deepEqual(open, [1, 2]);
  // The override still closes the row you toggle.
  assert.deepEqual(toggleExpanded(open, 1, { multiple: true }), [2]);
});

test('toggleExpanded: pure — the input array is never mutated', () => {
  const open = [1];
  const next = toggleExpanded(open, 2);
  assert.deepEqual(open, [1], 'the input still holds its own row');
  assert.notEqual(next, open, 'the result is a new array (Svelte sees the assignment)');
  const closed = toggleExpanded(open, 1);
  assert.deepEqual(open, [1], 'closing never splices the input');
  assert.notEqual(closed, open);
});

test('seedExpanded: the named row when it exists, nothing otherwise', () => {
  const has = (n) => rows.includes(n);
  assert.deepEqual(seedExpanded(2, has), [2]);
  assert.deepEqual(seedExpanded(9, has), [], 'a row the table does not have seeds nothing');
  assert.deepEqual(seedExpanded('', has), [], 'no row named');
  assert.deepEqual(seedExpanded(null, has), [], 'no row named');
  assert.deepEqual(seedExpanded(undefined, has), [], 'no row named');
  // The default has() accepts anything: a host without rows still seeds one.
  assert.deepEqual(seedExpanded(7), [7]);
});

test('seedExpanded: the host normalizes the route value before seeding', () => {
  // ?round=2 arrives as a string; the host reads it as the row id it means
  // (Number) before seeding, so the open set holds the same ids the rows do.
  const has = (n) => rows.includes(n);
  assert.deepEqual(seedExpanded(Number('2'), has), [2]);
  assert.deepEqual(seedExpanded(Number('9'), has), [], 'not a row of this table');
  assert.deepEqual(seedExpanded(Number('abc'), has), [], 'garbage seeds nothing');
});
