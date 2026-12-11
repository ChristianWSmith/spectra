// test-dom.mjs — runs every jsdom DOM harness (test/*.dom.mjs) and fails unless each one
// exits 0, prints no FAIL or UNCAUGHT line, AND executes at least the checks its floor
// pins. The floor comes from EXPECTED in test/driverchecks.mjs — the same table and the
// same countChecks rule test/driver-liveness.mjs probes with — so the suite path itself
// catches a harness that silently loses checks or a driver that never opted in, in ONE
// pass over every harness (the liveness guard stays the standalone debugging tool; it is
// not a second suite step). A harness's uncaught-error handler keeps the process alive,
// so the exit code alone is not the verdict. Run from src/frontend:
//   node scripts/test-dom.mjs            (npm run test:dom)
import { readdirSync } from 'node:fs';
import { spawnSync } from 'node:child_process';
import { join } from 'node:path';
import { EXPECTED, countChecks } from '../test/driverchecks.mjs';

const files = readdirSync('test').filter((f) => f.endsWith('.dom.mjs')).sort();
const bad = [];
const stale = Object.keys(EXPECTED).filter((f) => !files.includes(f));
for (const f of files) {
  const p = join('test', f);
  const r = spawnSync(process.execPath, [p], { encoding: 'utf8', timeout: 300_000, maxBuffer: 64 * 1024 * 1024 });
  const out = `${r.stdout || ''}${r.stderr || ''}`;
  const lines = out.split('\n').filter((l) => /^\s*FAIL\b|UNCAUGHT/.test(l));
  const checks = countChecks(out);
  const floor = EXPECTED[f];
  const reasons = [];
  if (r.status !== 0) reasons.push(`exit ${r.status ?? r.signal}`);
  reasons.push(...lines.slice(0, 10).map((l) => l.trim().slice(0, 300)));
  if (floor === undefined) {
    reasons.push('not pinned in EXPECTED — opt in with its real executed-check count (test/driverchecks.mjs)');
  } else if (checks < floor) {
    reasons.push(`${checks} check(s) executed, pinned minimum ${floor} — vacuous run`);
    // What someone needs to see when a harness reports green but runs short:
    const tail = out.split('\n').filter((l) => l.trim() !== '').slice(-3);
    reasons.push(...tail.map((l) => l.trim().slice(0, 300)));
  }
  const ok = r.status === 0 && lines.length === 0 && floor !== undefined && checks >= floor;
  console.log(`${ok ? 'ok  ' : 'FAIL'} ${f} (${checks} checks${floor === undefined ? '' : `, floor ${floor}`})`);
  if (!ok) {
    bad.push(f);
    for (const l of reasons) console.log(`     ${l}`);
  }
}
if (stale.length) {
  console.log(`FAIL stale EXPECTED entr(ies) — no such driver file: ${stale.join(', ')}`);
  bad.push(...stale);
}
console.log(`\n${files.length - files.filter((f) => bad.includes(f)).length}/${files.length} DOM harnesses clean`);
if (bad.length) {
  console.log(`failed: ${bad.join(', ')}`);
  process.exit(1);
}
