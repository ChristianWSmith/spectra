// The trash-can and X rule (AGENTS.md, Conventions): a trash codicon marks data loss and is red at
// rest; an X marks dismissal or non-destructive removal and is never red. These pins read the
// stylesheet and the sources, so a new control that breaks the rule fails here.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const LIB = path.dirname(fileURLToPath(import.meta.url));
const STYLE = path.join(LIB, '../../public/style.css');

function svelteFiles(dir) {
  const out = [];
  for (const name of readdirSync(dir)) {
    const p = path.join(dir, name);
    if (statSync(p).isDirectory()) out.push(...svelteFiles(p));
    else if (name.endsWith('.svelte')) out.push(p);
  }
  return out;
}

test('every trash codicon is red at rest through the one shared rule', () => {
  const css = readFileSync(STYLE, 'utf8');
  const rules = [...css.matchAll(/^\.codicon-trash\s*\{([^}]*)\}/gm)];
  assert.equal(rules.length, 1, 'one .codicon-trash rule in style.css');
  assert.match(rules[0][1], /color:\s*var\(--danger\)/);
});

test('no component sets its own colour on a trash codicon', () => {
  for (const file of svelteFiles(LIB)) {
    const lines = readFileSync(file, 'utf8').split('\n');
    lines.forEach((line, i) => {
      if (!line.includes('codicon-trash')) return;
      const around = lines.slice(Math.max(0, i - 1), i + 2).join(' ');
      assert.doesNotMatch(around, /style[:=][^>]*color/, `${file}:${i + 1} colours a trash codicon`);
    });
  }
});

test('no X (codicon-close) sits on a danger button', () => {
  for (const file of svelteFiles(LIB)) {
    const lines = readFileSync(file, 'utf8').split('\n');
    lines.forEach((line, i) => {
      if (!line.includes('codicon-close')) return;
      const around = lines.slice(Math.max(0, i - 4), i + 1).join(' ');
      assert.doesNotMatch(around, /\bdanger\b/, `${file}:${i + 1} is an X on a danger button`);
    });
  }
});
