import test from 'node:test';
import assert from 'node:assert/strict';

import { toggleSortStack } from './sortstate.js';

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
