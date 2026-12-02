// slotstate.test.js — the Slot's normalization (slotstate.js): every read shape and state word.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { slotState } from './slotstate.js';
import { DASH } from '../fmt.js';
import { OWNER_GONE_MESSAGE, OwnerGoneError } from '../componentruntime/owner.js';

const metric = (over) => ({ name: 'm', doc: '', state: 'fresh', error: '', value: null, valueKey: '', rows: [], n: null, ...over });

test('an undefined read has not arrived: pending', () => {
  assert.deepEqual(slotState(undefined), { kind: 'pending' });
});

test('a processing metric is pending', () => {
  assert.deepEqual(slotState(metric({ state: 'processing' })), { kind: 'pending' });
});

test('a fresh metric with a value shows the formatted value', () => {
  assert.deepEqual(slotState(metric({ value: 12 })), { kind: 'value', text: '12' });
  assert.deepEqual(slotState(metric({ value: 0.5 }), { format: (v) => `${v * 100}%` }), { kind: 'value', text: '50%' });
});

test('a progressive value slot shows its value', () => {
  assert.deepEqual(slotState({ state: 'value', value: 'Alpha', error: '', cause: null }), { kind: 'value', text: 'Alpha' });
});

test('a no-data metric shows the dash', () => {
  assert.deepEqual(slotState(metric({ state: 'no-data' })), { kind: 'fallback', text: DASH });
});

test('a progressive nodata slot shows the dash', () => {
  assert.deepEqual(slotState({ state: 'nodata', value: null }, { fallback: '-' }), { kind: 'fallback', text: '-' });
});

test('a behind metric with nothing stored shows the dash, never an error', () => {
  assert.deepEqual(slotState(metric({ state: 'behind' })), { kind: 'fallback', text: DASH });
});

test('a failed metric shows its error text', () => {
  assert.deepEqual(slotState(metric({ state: 'failed', error: 'compute broke' })), { kind: 'error', text: 'compute broke' });
});

test('a failed read with a failed override shows the override', () => {
  assert.deepEqual(
    slotState(metric({ state: 'failed', error: 'compute broke' }), { failed: 'Could not load' }),
    { kind: 'error', text: 'Could not load' },
  );
});

test('an owner-gone read renders nothing, even with a failed override', () => {
  const gone = metric({ state: 'failed', error: OWNER_GONE_MESSAGE });
  assert.deepEqual(slotState(gone), { kind: 'empty' });
  assert.deepEqual(slotState(gone, { failed: 'Could not load' }), { kind: 'empty' });
});

test('a progressive slot whose cause is the owner-gone refusal renders nothing', () => {
  assert.deepEqual(slotState({ state: 'failed', error: OWNER_GONE_MESSAGE, cause: new OwnerGoneError() }), { kind: 'empty' });
});

test('a pending progressive slot is pending', () => {
  assert.deepEqual(slotState({ state: 'pending', value: null, error: '', cause: null }), { kind: 'pending' });
});

test('a progressive failed slot shows its error', () => {
  assert.deepEqual(
    slotState({ state: 'failed', value: null, error: 'boom', cause: new Error('boom') }),
    { kind: 'error', text: 'boom' },
  );
});
