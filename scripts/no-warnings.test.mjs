// Tests for scripts/no-warnings.mjs: the wrapper's verdict on a command's output.
// Run: node --test scripts/no-warnings.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { cleanLines, findWarnings, applyExceptions } from './no-warnings.mjs';

const WRAPPER = fileURLToPath(new URL('./no-warnings.mjs', import.meta.url));

// Runs the wrapper around a node one-liner that prints `script`'s output.
function wrap(script, step = 'unit') {
  return spawnSync(process.execPath, [WRAPPER, step, '--', process.execPath, '-e', script], { encoding: 'utf8' });
}

test('a clean command passes with its output unchanged', () => {
  const r = wrap("console.log('all good')");
  assert.equal(r.status, 0);
  assert.equal(r.stdout, 'all good\n');
});

test('a compiler warning on stdout fails the step', () => {
  const r = wrap("console.log('main.c:3:5: warning: unused variable')");
  assert.equal(r.status, 1);
  assert.match(r.stderr, /printed 1 warning line/);
});

test('a warning on stderr fails the step', () => {
  const r = wrap("console.error('npm WARN deprecated left-pad@1.0.0')");
  assert.equal(r.status, 1);
});

test('a coloured warning line is still a warning', () => {
  const r = wrap("console.error('\\x1b[33mwarning: \\x1b[0mshadowed')");
  assert.equal(r.status, 1);
});

test('a carriage return does not hide a warning on the same line', () => {
  const r = wrap("process.stdout.write('progress 50%\\rld: warning: x\\n')");
  assert.equal(r.status, 1);
});

test('a failing command keeps its exit code', () => {
  const r = wrap("console.log('fine'); process.exit(3)");
  assert.equal(r.status, 3);
});

test('a test title that mentions a warning does not fail the step', () => {
  const r = wrap("console.log('✔ after the timeout the start proceeds with a warning (21ms)')\nconsole.log('warnings are reported on stderr')");
  assert.equal(r.status, 0);
});

test('the forms: vite, svelte gate, node deprecation, logger WARN', () => {
  const lines = cleanLines(
    ['(!) chunk is large', '[vite-plugin-svelte] src/a.svelte:1:2 x', '[svelte warning gate] code: m',
     '(node:1) DeprecationWarning: punycode', '[WARN] careful', 'WARNING: something'].join('\n'),
  );
  assert.equal(findWarnings(lines).length, 6);
  assert.deepEqual(findWarnings(cleanLines('a test named deprecated and warnings')), []);
});

test('an exception hides one matching line for its step, and is stale when nothing matches', () => {
  const ex = [{ step: 's', pattern: 'legacy', reason: 'r', removal: 'x' }];
  assert.deepEqual(applyExceptions(['legacy: warning: a'], ex, 's'), { kept: [], stale: [] });
  assert.deepEqual(applyExceptions(['warning: b'], ex, 's').kept, ['warning: b']);
  assert.equal(applyExceptions([], ex, 's').stale.length, 1);
  assert.equal(applyExceptions([], ex, 'other').stale.length, 0);
});

// Real lines, copied from the owner's build log and from the tools' own output.
test('real lines: the owner log time-stamped plugin line, rolldown, vite, npm, linker, Warning: capitalised', () => {
  const real = [
    '8:36:48 PM [vite-plugin-svelte] src/App.svelte:657:19 `class:` directives are deprecated. Use a `class` attribute with an object or array instead',
    '[UNRESOLVED_IMPORT] Warning: Could not resolve "x" in src/a.js',
    '(!) Some chunks are larger than 500 kB after minification.',
    'npm WARN deprecated inflight@1.0.6: this module is not supported',
    '/usr/bin/ld: warning: cannot find entry symbol _start; not setting start address',
    'Warning: Invalid option for the build',
    'WARNING: pkg-config is missing',
  ];
  assert.equal(findWarnings(cleanLines(real.join('\n'))).length, real.length);
});

test('our own output that is not a warning: test titles, log lines and summaries', () => {
  const ours = [
    '✔ after the timeout the start proceeds with a warning (21ms)',
    '✔ an abort clears the timeout, so no late warning fires (40ms)',
    '✔ the C4 ending: the whine starts 2 s before the blast, the warning 1 s before (4ms)',
    'ℹ tests 1025',
    'test at src/lib/libraryhealth.test.js:52:11',
    'spectra: data dir /home/x/.xdg/data (no warnings configured)',
  ];
  assert.deepEqual(findWarnings(cleanLines(ours.join('\n'))), []);
});

// A signal to the wrapper reaches the command, and the wrapper then ends by that signal.
test('SIGTERM to the wrapper ends the command and the wrapper by that signal', async () => {
  const { spawn } = await import('node:child_process');
  const child = spawn(process.execPath, [WRAPPER, 'sig', '--', process.execPath, '-e', "console.log('ready'); setTimeout(() => {}, 60000)"], { stdio: ['ignore', 'pipe', 'pipe'] });
  await new Promise((resolve) => child.stdout.once('data', resolve));
  child.kill('SIGTERM');
  const [code, signal] = await new Promise((resolve) => child.on('close', (c, s) => resolve([c, s])));
  assert.equal(code, null);
  assert.equal(signal, 'SIGTERM');
});
