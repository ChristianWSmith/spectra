import test from 'node:test';
import assert from 'node:assert/strict';

import { toggleSortStack, sortRows } from './sortstate.js';

test('toggleSortStack flips the primary key, or makes another key primary, descending first', () => {
  const stack = [
    { key: 'name', desc: false },
    { key: 'kd', desc: true },
  ];
  assert.deepEqual(toggleSortStack(stack, 'kd'), [
    { key: 'name', desc: false },
    { key: 'kd', desc: false },
  ]);
  assert.deepEqual(toggleSortStack(stack, 'adr'), [
    { key: 'name', desc: false },
    { key: 'kd', desc: true },
    { key: 'adr', desc: true },
  ]);
});

test('sortRows: the newest key is primary, earlier keys break its ties, a missing value sorts last', () => {
  const rows = [
    { name: 'b', kills: 3 },
    { name: 'a', kills: 3 },
    { name: 'c', kills: null },
    { name: 'd', kills: 5 },
  ];
  const get = (k, p) => p[k];
  // Stack: name ascending first, then kills descending as the primary key.
  const sorted = sortRows(rows, [{ key: 'name', desc: false }, { key: 'kills', desc: true }], get);
  assert.deepEqual(sorted.map((p) => p.name), ['d', 'a', 'b', 'c']);
});
