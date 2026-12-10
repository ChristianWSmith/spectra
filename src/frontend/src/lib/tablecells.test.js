// tablecells.test.js — THE table-cell rule (public/style.css, Tables section): a
// .data-table cell keeps display: table-cell, a cell aligns through text-align, and
// flex layout belongs on an inner wrapper. Why it matters: a <td>/<th> whose display
// is anything else stops being a table-cell box, the table wraps it in an anonymous
// cell, and its border-bottom leaves border-collapse — the row line paints at the
// flex box's own bottom instead of at the row's shared separator (the raised line
// under a row's content). display: none is the one other legal value: it drops a
// column (td.util-coord in the throw log).
//
// What this pins:
//   1. no stylesheet rule and no component <style> sets a display other than
//      table-cell/none on a selector that can match a .data-table cell — unless a
//      rule scoped to .data-table forces display: table-cell back on that same
//      subject (the dual-use class pattern: .row-actions is a flex row for the
//      Settings spans, and `.view .data-table td.row-actions` puts the cell back);
//   2. the throw log's play cells (.util-actions, in the rows and in the heatmap
//      selection popup) carry no display of their own and align with text-align;
//   3. the rule itself is stated in style.css beside the row-actions note.
//
// Blind spots: a class built by an expression on the cell (class={…}), a selector
// built in JS, a comma inside a :not()/ :is() argument, and a repair rule whose
// specificity loses to a later, more specific display — those need review, not
// this test. Every table in the app is a .data-table (components/DataTable.svelte
// and the hand-written <table> tags), which is what lets the cell class stand in
// for "cell of a .data-table".
//
// Run: node --test src/lib/tablecells.test.js   (from frontend/)

import test from 'node:test';
import assert from 'node:assert/strict';
import { readdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const SRC = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const PUBLIC = path.resolve(SRC, '../public');
const STYLESHEETS = ['style.css', 'style-m3a.css', 'style-m3b.css'];
// The only display values a .data-table cell may take.
const LEGAL = new Set(['table-cell', 'none']);

function walk(dir, out = []) {
  for (const name of readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, name.name);
    if (name.isDirectory()) walk(full, out);
    else if (/\.(svelte|js)$/.test(name.name) && !/\.test\.js$/.test(name.name)) out.push(full);
  }
  return out;
}

const rel = (file) => path.relative(path.resolve(SRC, '..'), file).split(path.sep).join('/');

// Every class written on a <td>/<th> in the app source.
const cellClasses = new Set();
for (const file of walk(SRC)) {
  const src = readFileSync(file, 'utf8');
  for (const tag of src.matchAll(/<(td|th)\b[^>]*>/g)) {
    for (const m of tag[0].matchAll(/class="([^"]*)"/g)) {
      for (const c of m[1].split(/\s+/)) if (c && !c.includes('{')) cellClasses.add(c);
    }
  }
}

// A flat rule list: comments stripped, one @media level deep (the stylesheets are
// flat; a media block's inner rules parse with their own selectors).
function cssRules(css) {
  const clean = css.replace(/\/\*[\s\S]*?\*\//g, '');
  const rules = [];
  const re = /([^{}]+)\{([^{}]*)\}/g;
  let m;
  while ((m = re.exec(clean))) rules.push({ selector: m[1].trim(), body: m[2] });
  return rules;
}

const displays = (body) =>
  [...body.matchAll(/(?:^|[\s;])display\s*:\s*([^;}]+)/g)].map((m) => m[1].trim().split(/\s+/)[0]);

// The subject of one comma-separated part: its last simple selector.
const subjectOf = (part) => part.trim().split(/\s+/).pop() || '';
const typeOf = (subject) => (subject.match(/^([a-z][a-z0-9-]*)/) || [])[1] || '';
const classesOf = (subject) => [...subject.matchAll(/\.([A-Za-z0-9_-]+)/g)].map((m) => m[1]);

// Can this subject match a table cell? A td/th type, or a class a cell wears.
const canMatchCell = (subject) => {
  const type = typeOf(subject);
  if (type === 'td' || type === 'th') return true;
  return classesOf(subject).some((c) => cellClasses.has(c));
};

// The dual-use escape: a .data-table-scoped rule forces display: table-cell back on
// this subject, so the cell wins its table-cell box however the base rule reads.
const repaired = (rules, subject) => {
  const want = classesOf(subject);
  return rules.some(
    (r) =>
      /\.data-table/.test(r.selector) &&
      displays(r.body).includes('table-cell') &&
      r.selector
        .split(',')
        .some((part) => {
          const token = subjectOf(part);
          return want.length
            ? classesOf(token).some((c) => want.includes(c))
            : typeOf(token) === 'td' || typeOf(token) === 'th';
        }),
  );
};

// Every rule the invariant covers: the three stylesheets, then each component's own
// <style> block (a svelte scope suffix never changes the selector's subject).
const allRules = [];
for (const name of STYLESHEETS) {
  const file = path.join(PUBLIC, name);
  for (const r of cssRules(readFileSync(file, 'utf8'))) allRules.push({ file: `public/${name}`, ...r });
}
for (const file of walk(SRC).filter((f) => f.endsWith('.svelte'))) {
  const src = readFileSync(file, 'utf8');
  const style = src.match(/<style>([\s\S]*?)<\/style>/);
  if (!style) continue;
  for (const r of cssRules(style[1])) allRules.push({ file: rel(file), ...r });
}

test('no rule puts another display on a .data-table cell without a .data-table repair', () => {
  const bad = [];
  for (const rule of allRules) {
    for (const value of displays(rule.body)) {
      if (LEGAL.has(value)) continue;
      for (const part of rule.selector.split(',')) {
        const subject = subjectOf(part);
        if (!canMatchCell(subject)) continue;
        if (repaired(allRules, subject)) continue;
        bad.push(`${rule.file}: "${rule.selector}" sets display: ${value} on the cell subject ${subject}`);
      }
    }
  }
  assert.deepEqual(
    bad,
    [],
    'a .data-table cell keeps display: table-cell (align with text-align; flex goes on an inner wrapper; display: none drops a column)',
  );
});

test('the throw log play cells carry no display of their own and align with text-align', () => {
  const rules = cssRules(readFileSync(path.join(PUBLIC, 'style-m3a.css'), 'utf8'));
  const base = rules.find((r) => r.selector === '.util-actions');
  const inRows = rules.find((r) => r.selector === '.util-throws .util-actions');
  assert.ok(base, 'style-m3a.css has the base .util-actions rule');
  assert.ok(inRows, 'style-m3a.css has the .util-throws .util-actions rule');
  for (const [name, rule] of [['.util-actions', base], ['.util-throws .util-actions', inRows]]) {
    assert.deepEqual(displays(rule.body), [], `${name} must not set display`);
    assert.match(rule.body, /text-align:\s*(left|center)/, `${name} aligns its button with text-align`);
  }
  assert.match(base.body, /text-align:\s*left/, 'the play cell sits at the start of its own track');
  assert.match(inRows.body, /text-align:\s*center/, 'the play button sits centred in the fixed column');
});

test('style.css states the table-cell rule beside the row-actions note', () => {
  const css = readFileSync(path.join(PUBLIC, 'style.css'), 'utf8');
  assert.match(css, /A \.data-table cell keeps display: table-cell/, 'the rule is documented in the Tables section');
  assert.match(css, /\.view \.data-table td\.row-actions\s*\{[^}]*display:\s*table-cell/, 'the row-actions cell is forced back to table-cell');
});
