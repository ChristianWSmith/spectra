import { test } from 'node:test';
import assert from 'node:assert/strict';
import { isResizeObserverNotice } from './eventerrors.js';

test('the ResizeObserver loop notice is not a component error', () => {
  assert.equal(isResizeObserverNotice({ message: 'ResizeObserver loop completed with undelivered notifications.' }), true);
  assert.equal(isResizeObserverNotice({ message: 'ResizeObserver loop limit exceeded' }), true);
});

test('any other window error is still routed', () => {
  assert.equal(isResizeObserverNotice({ message: 'Cannot read properties of undefined' }), false);
  assert.equal(isResizeObserverNotice({ message: '' }), false);
  assert.equal(isResizeObserverNotice(undefined), false);
});
