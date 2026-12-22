// test-dom-verdict.mjs — the pass/fail verdict for ONE DOM harness run, shared by
// scripts/test-dom.mjs (the sweep) and its test (scripts/test-dom-verdict.test.mjs).
// A harness is clean only when all of these hold, whatever app it drives:
//   - it exits 0 (a signal or a non-zero status is a failure);
//   - no line starts with FAIL, UNCAUGHT or REJECTION (the harness error-handlers print
//     those; the exit code alone cannot be trusted, because the handlers keep the process
//     alive). Anchored at line start: a passing check may quote the word in its name;
//   - it executes at least one check, and at least its pinned floor (a vacuous run is a
//     failure even when the floor is missing or zero);
//   - it is pinned in EXPECTED (test/driverchecks.mjs) at all.
import { countChecks } from '../test/driverchecks.mjs';

export const FAILURE_LINE = /^\s*(?:FAIL|UNCAUGHT|REJECTION)\b/;

export function verdict({ status, signal, out, floor }) {
  const lines = out.split('\n').filter((l) => FAILURE_LINE.test(l));
  const checks = countChecks(out);
  const reasons = [];
  if (status !== 0) reasons.push(`exit ${status ?? signal}`);
  reasons.push(...lines.slice(0, 10).map((l) => l.trim().slice(0, 300)));
  if (floor === undefined) {
    reasons.push('not pinned in EXPECTED — opt in with its real executed-check count (test/driverchecks.mjs)');
  } else if (checks === 0 || checks < floor) {
    reasons.push(`${checks} check(s) executed, pinned minimum ${floor} — vacuous run`);
    const tail = out.split('\n').filter((l) => l.trim() !== '').slice(-3);
    reasons.push(...tail.map((l) => l.trim().slice(0, 300)));
  }
  const ok = status === 0 && lines.length === 0 && floor !== undefined && checks > 0 && checks >= floor;
  return { ok, checks, reasons };
}
