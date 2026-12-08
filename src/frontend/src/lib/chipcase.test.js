// chipcase.test.js — the "chips are lowercase" rule (AGENTS.md, Style; owner,
// 2026-12-08). Every chip is lowercase: the base `.chip` rule in public/style.css
// sets text-transform: lowercase. A chip whose text keeps its own case (a team
// or player name, CT/T, W/L, kill-flag codes, round labels, user-typed tokens,
// SQL column types, error text) takes the `keep-case` class (raw markup) or the
// `keepCase` prop (components/Chip.svelte); `.chip.keep-case` sets none.
//
// What this pins, and what it cannot see:
//   1. CSS: no chip rule (`.chip`, or a chip-like class listed in CHIP_LIKE) sets a
//      text-transform other than lowercase; `none` only where `.keep-case` is in
//      the selector. The base `.chip` rule must set lowercase.
//   2. Escape hatch ledger: every `keep-case` / `keepCase` use in src/lib is counted
//      per file and must match KEEP_CASE_LEDGER with a one-line reason. A new use,
//      or a removed one, fails until the ledger says why.
//   3. Chip strings: on a line that opens a chip (class="… chip …" or <Chip>), and the
//      two lines after it, a catalog string in TEXT position (not an attribute) that
//      starts with a capital letter fails, unless that window carries keep-case.
//   Blind spots: a chip whose text comes from a variable or a function (only the
//   S.group.key references on the window are read), a catalog key used as a chip
//   text on a line outside that window, a chip-like class that is not in CHIP_LIKE
//   (pc-chip, for example, carries no chip look or text transform at all), and
//   markup built in JS strings. Those need review, not this test.
//
// Run: node --test src/lib/chipcase.test.js   (from frontend/)

import test from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import * as S from './strings/index.js';

const LIB = path.dirname(fileURLToPath(import.meta.url));
const PUBLIC = path.resolve(LIB, '../../public');

const STYLESHEETS = ['style.css', 'style-m3a.css', 'style-m3b.css'];

// Chip-like classes that are not `.chip` but wear a chip's look or text. Their rules
// fall under the same text-transform rule as `.chip`.
const CHIP_LIKE = ['econ-cls', 'comb-kind-chip', 'util-kind', 'lm-cat', 'tk-tok', 'chip-block'];

// The escape hatch, each use with its reason. Counts are of `keep-case` and `keepCase`
// occurrences in the file (markup, script and comments alike).
const KEEP_CASE_LEDGER = {
  'components/Chip.svelte': { n: 4, why: 'the keepCase prop that renders the keep-case class (its doc comment and declaration included)' },
  'components/EventFlags.svelte': { n: 1, why: 'kill-flag codes HS WB NS SMK BLD AFL' },
  'components/WinnerCell.svelte': { n: 1, why: 'winning team names (team colour) and the CT/T side label when no team name resolves' },
  'components/TokenSelect.svelte': { n: 1, why: 'user-typed tokens: player, map and metric names' },
  'components/PlayerCard.svelte': { n: 1, why: 'the CT/T side marker' },
  'components/PlayerPicker.svelte': { n: 2, why: 'the CT/T/? side marker on the picker chip and its rows' },
  'components/LandmarkRow.svelte': { n: 2, why: 'round labels RD7 / R7 and the W/K letters of warmup and knife rounds' },
  'builtins/econ/EconRounds.svelte': { n: 4, why: 'the CT/T side label on the round winner chip and on each team’s buy cell and why row' },
  'builtins/profile/HistoryPanel.svelte': { n: 2, why: 'W/L match outcome letters and the CT/T start-side marker' },
  'builtins/profile/SidesPanel.svelte': { n: 1, why: 'the CT/T side label' },
  'builtins/match/MatchRounds.svelte': { n: 1, why: 'kill-flag codes HS WB NS SMK BLD AFL' },
  'views/Replay.svelte': { n: 3, why: 'the snapshot error text, the clip state line (file names and error text) and the round label R7' },
  'views/SqlConsole.svelte': { n: 1, why: 'SQL column types as the database reports them' },
};

function walk(dir, out = []) {
  for (const name of readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, name.name);
    if (name.isDirectory()) walk(full, out);
    else if (/\.(svelte|js)$/.test(name.name) && !/\.test\.js$/.test(name.name)) out.push(full);
  }
  return out;
}

const relLib = (file) => path.relative(LIB, file).split(path.sep).join('/');

// A CSS rule list: comments stripped, no nesting (the stylesheets are flat or one @media deep).
function cssRules(css) {
  const clean = css.replace(/\/\*[\s\S]*?\*\//g, '');
  const rules = [];
  const re = /([^{}]+)\{([^{}]*)\}/g;
  let m;
  while ((m = re.exec(clean))) rules.push({ selector: m[1].trim(), body: m[2] });
  return rules;
}

const textTransforms = (body) => [...body.matchAll(/text-transform\s*:\s*([^;}]+)/g)].map((x) => x[1].trim());

const CHIP_SELECTOR = (sel) =>
  /\.chip(?![\w-])/.test(sel) || CHIP_LIKE.some((c) => new RegExp(`\\.${c}(?![\\w-])`).test(sel));

test('CSS — the base .chip rule is lowercase, and .chip.keep-case is the escape hatch', () => {
  const css = readFileSync(path.join(PUBLIC, 'style.css'), 'utf8');
  const rules = cssRules(css);
  const base = rules.find((r) => r.selector === '.chip');
  assert.ok(base, 'style.css has a plain .chip rule');
  assert.deepEqual(textTransforms(base.body), ['lowercase'], '.chip must set text-transform: lowercase');
  const hatch = rules.find((r) => r.selector === '.chip.keep-case');
  assert.ok(hatch, 'style.css has a .chip.keep-case rule');
  assert.deepEqual(textTransforms(hatch.body), ['none'], '.chip.keep-case must set text-transform: none');
});

test('CSS — no chip rule sets a text-transform other than lowercase (none only under .keep-case)', () => {
  const bad = [];
  for (const name of STYLESHEETS) {
    const rules = cssRules(readFileSync(path.join(PUBLIC, name), 'utf8'));
    for (const r of rules) {
      if (!CHIP_SELECTOR(r.selector)) continue;
      for (const value of textTransforms(r.body)) {
        const ok = value === 'lowercase' || (value === 'none' && /\.keep-case\b/.test(r.selector));
        if (!ok) bad.push(`${name}: "${r.selector}" sets text-transform: ${value}`);
      }
    }
  }
  assert.deepEqual(bad, [], 'chip rules must not set their own case; use keep-case for names and codes');
});

test('Keep-case ledger — every keep-case / keepCase use is listed with its reason', () => {
  const counts = {};
  for (const file of walk(LIB)) {
    // The user guide (lib/docs) names the class in prose, and the generated builtin
    // sources (gitignored) are copies of the .svelte files; neither is a use.
    const rel = relLib(file);
    if (rel.startsWith('docs/') || rel.startsWith('builtins/generated/')) continue;
    const n = (readFileSync(file, 'utf8').match(/\bkeep-case\b|\bkeepCase\b/g) || []).length;
    if (n) counts[relLib(file)] = n;
  }
  const files = new Set([...Object.keys(counts), ...Object.keys(KEEP_CASE_LEDGER)]);
  const problems = [];
  for (const f of files) {
    const want = KEEP_CASE_LEDGER[f]?.n ?? 0;
    const have = counts[f] ?? 0;
    if (want !== have) problems.push(`${f}: ledger says ${want}, source has ${have}`);
  }
  for (const [f, entry] of Object.entries(KEEP_CASE_LEDGER)) {
    assert.ok(entry.why && !entry.why.includes('\n'), `${f}: the ledger needs a one-line reason`);
  }
  assert.deepEqual(problems, [], 'update KEEP_CASE_LEDGER (with the reason) when a keep-case use is added or removed');
});

// The chip-opening markup: a raw chip class or a <Chip> component.
const CHIP_OPEN = /class="(?:[^"]*\s)?chip(?=[\s"])|<Chip[\s>]/;

// Is the match at `idx` in TEXT position on its line? True at the line start (a
// continuation line that begins with the expression) or right after a tag's `>`
// with no `=` in between (so `title={S.x}` is an attribute, `>{S.x}` is text).
function inTextPosition(line, idx) {
  const before = line.slice(0, idx);
  return /(^\s*|>[^<>=]*)$/.test(before);
}

test('Chip strings — a catalog string in a chip\'s text position is not capitalized', () => {
  const problems = [];
  for (const file of walk(LIB)) {
    if (!file.endsWith('.svelte')) continue;
    const lines = readFileSync(file, 'utf8').split('\n');
    lines.forEach((line, i) => {
      if (!CHIP_OPEN.test(line)) return;
      const window = lines.slice(i, i + 3);
      if (window.some((l) => /\bkeep-case\b|\bkeepCase\b/.test(l))) return;
      for (const wl of window) {
        for (const m of wl.matchAll(/S\.([a-zA-Z]\w*)\.(\w+)/g)) {
          if (!inTextPosition(wl, m.index)) continue;
          const value = S[m[1]]?.[m[2]];
          if (typeof value === 'string' && /^[A-Z]/.test(value)) {
            problems.push(`${relLib(file)}:${i + 1}: chip text S.${m[1]}.${m[2]} = "${value}" is capitalized`);
          }
        }
      }
    });
  }
  assert.deepEqual(problems, [], 'lowercase the catalog string, or mark the chip keep-case and add it to the ledger');
});
