#!/usr/bin/env node
// no-warnings: runs one build/check step and fails it when its output holds a warning.
//
// Usage: node scripts/no-warnings.mjs [--partial] [--sh] <step> -- <command> [args...]
//   --sh       the command is one string, run by sh -c (for recipes that end with a shell suffix)
//   --partial  the run covers only part of the step (a selected subset): stale-exception check is skipped
//
// The command's stdout and stderr stream to ours unchanged, live, and its exit code
// (or the signal that ended it) is passed on. When the command succeeds but its output
// has a warning line, we print the offending lines and exit 1. A warning line is one of
// the real forms a tool prints (see WARNING_FORMS below), matched after ANSI colour
// codes and carriage returns are removed, so neither hides a line. A test title that
// mentions a warning does not match: none of the forms is a bare word.
//
// Exceptions live in scripts/no-warnings.exceptions.json: a regex that must match a
// line of output, for one step, with the reason and what removes it. An exception that
// matches nothing in a run of its step is itself an error, so stale ones go away.
import { spawn } from 'node:child_process';
import { readFileSync, existsSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

export const WARNING_FORMS = [
  // compiler, linker and cgo lines: "file.c:1:2: warning: ...", "/usr/bin/ld: warning: ..."
  // and the capitalised tool forms: "Warning: ...", "WARNING: ...", "[CODE] Warning: ..." (rolldown)
  /(^|\s)(warning|Warning|WARNING): \S/,
  // Vite and its plugins, optionally after a time stamp ("8:36:48 PM [vite-plugin-svelte] ...")
  /(^|\s)\(!\) \S/,
  /(^|\s)\[vite-plugin-svelte\] \S/,
  // npm: "npm WARN ...", "npm warn ..."
  /^npm (WARN|warn)\b/,
  // Node: "(node:123) DeprecationWarning: ..." and "ExperimentalWarning: ..."
  /\b(DeprecationWarning|ExperimentalWarning|UnhandledPromiseRejectionWarning)\b/,
  // loggers: "WARN message", "[WARN] message", "WARN: message" at the start of a line
  /^\s*\[?(WARN|WARNING)\]?:?\s\S/,
  // Svelte's own gate line, printed by svelte.config.js
  /(^|\s)\[svelte warning gate\] /,
];

export const ANSI = /\x1b\[[0-9;?]*[ -\/]*[@-~]/g;

// Lines of a chunk, with ANSI codes and carriage-return overwrites removed.
export function cleanLines(text) {
  return text
    .replace(ANSI, '')
    .split(/\r\n|\n|\r/)
    .map((l) => l.trimEnd());
}

export function findWarnings(lines) {
  return lines.filter((l) => WARNING_FORMS.some((re) => re.test(l)));
}

// The exceptions that apply to this step. Each entry: {step, pattern, reason, removal}.
export function loadExceptions(file) {
  if (!existsSync(file)) return [];
  const list = JSON.parse(readFileSync(file, 'utf8'));
  for (const e of list) {
    for (const k of ['step', 'pattern', 'reason', 'removal']) {
      if (typeof e[k] !== 'string' || e[k].trim() === '') throw new Error(`exception without ${k}: ${JSON.stringify(e)}`);
    }
    new RegExp(e.pattern);
  }
  return list;
}

// Splits warnings into kept (not excepted) and the exceptions that matched nothing.
export function applyExceptions(warnings, exceptions, step) {
  const mine = exceptions.filter((e) => e.step === step);
  const used = new Set();
  const kept = warnings.filter((l) => {
    const hit = mine.find((e) => new RegExp(e.pattern).test(l));
    if (hit) used.add(hit);
    return !hit;
  });
  const stale = mine.filter((e) => !used.has(e));
  return { kept, stale };
}

function run(step, argv, { partial = false } = {}) {
  const here = dirname(fileURLToPath(import.meta.url));
  const exceptions = loadExceptions(join(here, 'no-warnings.exceptions.json'));
  const child = spawn(argv[0], argv.slice(1), { stdio: ['inherit', 'pipe', 'pipe'], shell: process.platform === 'win32' });
  const seen = [];
  let pending = { out: '', err: '' };
  const onChunk = (which, out) => (chunk) => {
    out.write(chunk);
    pending[which] += chunk.toString('utf8');
    const parts = pending[which].split(/\r\n|\n|\r/);
    pending[which] = parts.pop();
    seen.push(...parts);
  };
  child.stdout.on('data', onChunk('out', process.stdout));
  child.stderr.on('data', onChunk('err', process.stderr));
  child.on('error', (err) => {
    console.error(`no-warnings: cannot run ${argv[0]}: ${err.message}`);
    process.exitCode = 127;
  });
  child.on('close', (code, signal) => {
    seen.push(pending.out, pending.err);
    if (signal) {
      // Pass the signal on, as the command would have ended.
      process.kill(process.pid, signal);
      return;
    }
    if (code !== 0) {
      process.exitCode = code ?? 1;
      return;
    }
    const { kept, stale } = applyExceptions(findWarnings(cleanLines(seen.join('\n'))), exceptions, step);
    if (kept.length) {
      console.error(`no-warnings: step "${step}" printed ${kept.length} warning line(s):`);
      for (const l of [...new Set(kept)].slice(0, 40)) console.error(`  ${l.slice(0, 300)}`);
      console.error('Fix the cause; an exception needs a reason in scripts/no-warnings.exceptions.json.');
    }
    for (const e of partial ? [] : stale) {
      console.error(`no-warnings: exception for step "${step}" matched nothing: ${e.pattern} (${e.reason}). Remove it.`);
    }
    process.exitCode = kept.length || stale.length ? 1 : 0;
  });
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const args = process.argv.slice(2);
  const flags = new Set();
  while (args[0] === '--partial' || args[0] === '--sh') flags.add(args.shift());
  const sep = args.indexOf('--');
  if (sep !== 1 || args.length < 3) {
    console.error('usage: node scripts/no-warnings.mjs [--partial] [--sh] <step> -- <command> [args...]');
    process.exit(2);
  }
  const step = args[0];
  const cmd = args.slice(2);
  const argv = flags.has('--sh') ? ['sh', '-c', cmd.join(' ')] : cmd;
  run(step, argv, { partial: flags.has('--partial') });
}
