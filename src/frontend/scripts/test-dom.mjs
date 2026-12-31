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
//
// Harnesses run in parallel, SPECTRA_DOM_JOBS at a time (default DEFAULT_JOBS = 4: the full
// sweep took 193 s against 570 s serial, peak harness RSS 1.8 GB; 8 jobs gave 126 s at 3.0 GB). Each harness keeps its own state: its scratch
// folder under .dom-cache is named after the driver (copy-closure.mjs freshCache),
// and it reads the source tree but never writes to it. SPECTRA_DOM_SERIAL=1 forces
// one at a time (also SPECTRA_DOM_JOBS=1). Output stays in sorted harness order
// whatever finishes first.
import { readdirSync } from 'node:fs';
import { spawn } from 'node:child_process';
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
const DEFAULT_JOBS = 4;
const jobs = process.env.SPECTRA_DOM_SERIAL ? 1 : Math.max(1, Number(process.env.SPECTRA_DOM_JOBS) || DEFAULT_JOBS);

// One harness in its own process. Resolves with exit status, signal and combined output;
// a harness that outlives the 300 s budget is killed (signal set, status null).
function runOne(f) {
  return new Promise((resolve) => {
    const child = spawn(process.execPath, [join('test', f)], { stdio: ['ignore', 'pipe', 'pipe'] });
    let stdout = '';
    let stderr = '';
    child.stdout.on('data', (d) => { stdout += d; });
    child.stderr.on('data', (d) => { stderr += d; });
    const timer = setTimeout(() => child.kill(), 300_000);
    child.on('close', (status, signal) => {
      clearTimeout(timer);
      resolve({ status, signal, out: `${stdout}${stderr}` });
    });
  });
}

const bad = [];
const stale = full ? Object.keys(EXPECTED).filter((f) => !all.includes(f)) : [];
const results = new Array(files.length);
let next = 0;
let printed = 0;
// Print every finished harness whose predecessors have printed, so the log reads in order.
function flush() {
  while (printed < files.length && results[printed]) {
    const f = files[printed];
    const { status, signal, out } = results[printed];
    const floor = EXPECTED[f];
    const { ok, checks, reasons } = verdict({ status, signal, out, floor });
    console.log(`${ok ? 'ok  ' : 'FAIL'} ${f} (${checks} checks${floor === undefined ? '' : `, floor ${floor}`})`);
    if (!ok) {
      bad.push(f);
      for (const l of reasons) console.log(`     ${l}`);
    }
    printed++;
  }
}
async function worker() {
  while (next < files.length) {
    const i = next++;
    results[i] = await runOne(files[i]);
    flush();
  }
}
await Promise.all(Array.from({ length: Math.min(jobs, files.length) }, worker));
if (stale.length) {
  console.log(`FAIL stale EXPECTED entr(ies) — no such driver file: ${stale.join(', ')}`);
  bad.push(...stale);
}
console.log(`\n${files.length - files.filter((f) => bad.includes(f)).length}/${files.length} DOM harnesses clean`);
if (bad.length) {
  console.log(`failed: ${bad.join(', ')}`);
  process.exit(1);
}
