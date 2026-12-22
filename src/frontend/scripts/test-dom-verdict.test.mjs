// Tests for scripts/test-dom-verdict.mjs — the pass/fail verdict of one DOM harness run.
// Pins the classification on fixture output, independent of any app: a clean run passes,
// and each way a run can look green while failing (an error line at exit 0, a vacuous run,
// a missing pin, a non-zero exit) fails.
// Run: node --test scripts/test-dom-verdict.test.mjs   (from src/frontend)
import test from 'node:test';
import assert from 'node:assert/strict';
import { verdict } from './test-dom-verdict.mjs';

const ok2 = '  ok   first check\n  ok   second check\n';
const clean = { status: 0, signal: null, out: ok2, floor: 2 };

test('a clean run with its floor met passes', () => {
  const v = verdict(clean);
  assert.equal(v.ok, true);
  assert.equal(v.checks, 2);
});

test('an UNCAUGHT line at exit 0 fails the harness', () => {
  const v = verdict({ ...clean, out: ok2 + 'UNCAUGHT Cannot find module x\n' });
  assert.equal(v.ok, false);
  assert.match(v.reasons.join('\n'), /UNCAUGHT Cannot find module/);
});

test('a REJECTION line at exit 0 fails the harness', () => {
  const v = verdict({ ...clean, out: ok2 + 'REJECTION: boom\n' });
  assert.equal(v.ok, false);
});

test('a FAIL line at exit 0 fails the harness', () => {
  const v = verdict({ ...clean, out: ok2 + '  FAIL the thing\n' });
  assert.equal(v.ok, false);
});

test('an ok line that quotes the word REJECTION in its name is not an error line', () => {
  const v = verdict({ ...clean, out: '  ok   R7: routes a REJECTION to the callback\n  ok   b\n' });
  assert.equal(v.ok, true);
});

test('a non-zero exit fails, and so does a signal', () => {
  assert.equal(verdict({ ...clean, status: 1 }).ok, false);
  assert.equal(verdict({ ...clean, status: null, signal: 'SIGTERM' }).ok, false);
});

test('a run that executes zero checks fails even with floor 0', () => {
  const v = verdict({ status: 0, signal: null, out: 'nothing printed\n', floor: 0 });
  assert.equal(v.ok, false);
  assert.match(v.reasons.join('\n'), /0 check\(s\) executed/);
});

test('a run under its pinned floor fails as a vacuous run', () => {
  const v = verdict({ ...clean, floor: 3 });
  assert.equal(v.ok, false);
  assert.match(v.reasons.join('\n'), /pinned minimum 3/);
});

test('a harness with no EXPECTED pin fails even when green', () => {
  const v = verdict({ ...clean, floor: undefined });
  assert.equal(v.ok, false);
});
