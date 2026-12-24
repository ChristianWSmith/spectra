// analysisGate — the export start's wait for the analysis read to settle. Replay.svelte
// calls wait() before startVideoExportJob: it holds while unsettled, passes at once when
// settled, and gives up after a bounded timeout with a warning.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createAnalysisGate, ANALYSIS_SETTLE_TIMEOUT_MS } from './analysisGate.js';

// A start stand-in: records when the export would start.
function startRecorder(gate) {
  const calls = [];
  const start = async () => {
    await gate.wait();
    calls.push('start');
  };
  return { calls, start };
}

test('the timeout constant is 60 seconds', () => {
  assert.equal(ANALYSIS_SETTLE_TIMEOUT_MS, 60000);
});

test('an unsettled gate holds the start until settle()', async () => {
  const gate = createAnalysisGate({ timeoutMs: 5000, warn: () => assert.fail('no warning expected') });
  const rec = startRecorder(gate);
  const started = rec.start();
  await new Promise((r) => setTimeout(r, 10));
  assert.deepEqual(rec.calls, []);
  gate.settle();
  assert.equal(await started, undefined);
  assert.deepEqual(rec.calls, ['start']);
  assert.equal(gate.settled, true);
});

test('a settled gate starts without waiting', async () => {
  const gate = createAnalysisGate({ timeoutMs: 5000, warn: () => assert.fail('no warning expected') });
  gate.settle();
  assert.equal(await gate.wait(), true);
  const rec = startRecorder(gate);
  await rec.start();
  assert.deepEqual(rec.calls, ['start']);
});

test('after the timeout the start proceeds with a warning', async () => {
  const warnings = [];
  const gate = createAnalysisGate({ timeoutMs: 20, warn: (m) => warnings.push(m) });
  const rec = startRecorder(gate);
  await rec.start();
  assert.deepEqual(rec.calls, ['start']);
  assert.equal(warnings.length, 1);
  assert.match(warnings[0], /20 ms/);
  assert.equal(gate.settled, false);
});

test('reset() makes a settled gate wait again for the new load', async () => {
  const gate = createAnalysisGate({ timeoutMs: 20, warn: () => {} });
  gate.settle();
  gate.reset();
  assert.equal(gate.settled, false);
  assert.equal(await gate.wait(), false);
});

test('a waiter queued before reset() resolves on the next settle', async () => {
  const gate = createAnalysisGate({ timeoutMs: 5000, warn: () => assert.fail('no warning expected') });
  gate.settle();
  gate.reset();
  const pending = gate.wait();
  gate.settle();
  assert.equal(await pending, true);
});

test('settle() releases every waiter once', async () => {
  const gate = createAnalysisGate({ timeoutMs: 5000, warn: () => {} });
  const a = gate.wait();
  const b = gate.wait();
  gate.settle();
  gate.settle();
  assert.deepEqual(await Promise.all([a, b]), [true, true]);
});
