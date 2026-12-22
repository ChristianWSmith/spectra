// test-dom.mjs — runs every jsdom DOM harness (test/*.dom.mjs) and fails unless each one
// exits 0, prints no FAIL or UNCAUGHT line, AND executes at least the checks its floor
// pins. The floor comes from EXPECTED in test/driverchecks.mjs, so the suite path itself
// catches a harness that silently loses checks, a driver that never opted in, or a stale
// floor for a deleted driver, in ONE pass over every harness. A harness's uncaught-error
// handler keeps the process alive,
// so the exit code alone is not the verdict. Run from src/frontend:
//   node scripts/test-dom.mjs            (npm run test:dom — every harness)
//   node scripts/test-dom.mjs a.dom.mjs b.dom.mjs
// The argument form runs a SUBSET (automatic test selection, test-select.mjs): the
// per-harness floor still applies to every harness it runs, and an unknown name is an
// error rather than a silently empty sweep. The sweep-level stale-floor check belongs to
// the full run — a subset says nothing about harnesses it was not asked to run.
import { readdirSync } from 'node:fs';
import { spawnSync } from 'node:child_process';
import { join, basename } from 'node:path';
import { EXPECTED } from '../test/driverchecks.mjs';
import { verdict } from './test-dom-verdict.mjs';

const all = readdirSync('test').filter((f) => f.endsWith('.dom.mjs')).sort();
// Accept a bare harness name or a path to it (the selector hands out
// frontend-relative paths); anything else is an error, never an empty sweep.
const requested = process.argv.slice(2).map((f) => (all.includes(f) ? f : basename(f)));
const unknown = requested.filter((f) => !all.includes(f));
if (unknown.length) {
  console.error(`unknown harness(es): ${unknown.join(', ')}`);
  process.exit(2);
}
const full = requested.length === 0;
const files = full ? all : requested.slice().sort();
const bad = [];
const stale = full ? Object.keys(EXPECTED).filter((f) => !all.includes(f)) : [];
for (const f of files) {
  const p = join('test', f);
  const r = spawnSync(process.execPath, [p], { encoding: 'utf8', timeout: 300_000, maxBuffer: 64 * 1024 * 1024 });
  const out = `${r.stdout || ''}${r.stderr || ''}`;
  const floor = EXPECTED[f];
  const { ok, checks, reasons } = verdict({ status: r.status, signal: r.signal, out, floor });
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
