// builtintables.test.js — every built-in table renders through DataTable (components/DataTable.svelte),
// except the two matrices that do not fit its row-and-column shape. A built-in panel that
// hand-rolls a <table> (or its table-scroll wrapper) is a regression: the shared table owns
// the wrapper, the head and body sections, so the look and the scroll behaviour stay one.
// Run: node --test src/lib/builtintables.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const BUILTINS = fileURLToPath(new URL('./builtins', import.meta.url));

// The matrices stay hand-rolled: a duel matrix and a round grid are a two-axis grid whose
// cells are not rows of one record, so DataTable's head-and-body shape would bend.
const MATRICES = {
  'match/RoundGrid.svelte': 'a round-by-round grid: its cells are the rounds of each player, not records',
  'match/CombatDuelMatrix.svelte': 'a player-by-player duel matrix: a two-axis grid with a footer row of totals',
};

function svelteFiles(dir) {
  return readdirSync(dir).flatMap((name) => {
    const full = path.join(dir, name);
    if (statSync(full).isDirectory()) return name === 'generated' ? [] : svelteFiles(full);
    return name.endsWith('.svelte') ? [full] : [];
  });
}

const files = svelteFiles(BUILTINS).map((f) => ({ rel: path.relative(BUILTINS, f).split(path.sep).join('/'), src: readFileSync(f, 'utf8') }));

test('no built-in hand-rolls a table outside the matrices', () => {
  const raw = files.filter((f) => /<table[\s>]/.test(f.src) && !MATRICES[f.rel]).map((f) => f.rel);
  assert.deepEqual(raw, [], `hand-rolled <table> in: ${raw.join(', ')}`);
});

test('no built-in writes its own table-scroll wrapper', () => {
  const wrapped = files.filter((f) => /class="table-scroll/.test(f.src) && !MATRICES[f.rel]).map((f) => f.rel);
  assert.deepEqual(wrapped, [], `table-scroll wrapper written by: ${wrapped.join(', ')}`);
});

test('a matrix that stays hand-rolled is one of the named exceptions, and each still exists', () => {
  for (const [rel, why] of Object.entries(MATRICES)) {
    const f = files.find((x) => x.rel === rel);
    assert.ok(f, `${rel} exists`);
    assert.ok(/<table[\s>]/.test(f.src), `${rel} is still a matrix table (${why})`);
  }
});

test('every built-in that renders a DataTable imports it from spectra/helpers', () => {
  for (const f of files) {
    if (!/<DataTable[\s>]/.test(f.src)) continue;
    assert.ok(/import \{[^}]*\bDataTable\b[^}]*\} from 'spectra\/helpers'/.test(f.src), `${f.rel} imports DataTable from spectra/helpers`);
  }
});
