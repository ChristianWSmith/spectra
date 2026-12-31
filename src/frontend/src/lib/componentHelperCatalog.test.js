// componentHelperCatalog.test.js — the completion catalog for user components
// (lib/editor/helperCatalog.js) names exactly the helpers the frame gives a
// component. The prop is built in components/ComponentFrame.svelte and
// componentruntime/readapi.js; this reads those sources, so a helper added to the
// prop without a catalog entry (or a catalog entry left behind after its helper
// goes) fails here, not in a user's editor.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { dirname, join } from 'node:path';
import { SPECTRA_HELPERS, UI_PIECES, CONTEXT_FIELDS, componentCompletions } from './editor/helperCatalog.js';
import { BUILTIN_HELPERS } from './componentruntime/compile.js';

const here = dirname(fileURLToPath(import.meta.url));
const frame = readFileSync(join(here, 'components/ComponentFrame.svelte'), 'utf8');
const readapi = readFileSync(join(here, 'componentruntime/readapi.js'), 'utf8');

// The keys of the object literal that opens at `opener` (its braces balanced).
function literalKeys(src, opener) {
  const start = src.indexOf(opener);
  assert.ok(start >= 0, `${opener} is in the source`);
  let depth = 0;
  let i = src.indexOf('{', start);
  const from = i;
  for (; i < src.length; i++) {
    if (src[i] === '{') depth++;
    else if (src[i] === '}' && --depth === 0) break;
  }
  // Line comments carry commas and parens of their own: drop them before the scan.
  const body = src.slice(from + 1, i).replace(/\/\/.*$/gm, '');
  // Top-level keys only: strip nested braces and parens, then read the identifiers that start a line.
  let flat = '';
  let d = 0;
  for (const ch of body) {
    if (ch === '{' || ch === '(' || ch === '[') d++;
    else if (ch === '}' || ch === ')' || ch === ']') d--;
    else if (d === 0) flat += ch;
    else flat += ' ';
  }
  const keys = [];
  for (const part of flat.split(',')) {
    const getter = part.trim().match(/^get\s+(\w+)$/); // the parens of a getter's signature are flattened out
    if (getter) keys.push(getter[1]);
    const m = part.trim().match(/^(?:\.\.\.\s*\w+|(\w+)(?:\s*:|\s*$))/);
    if (m && m[1]) keys.push(m[1]);
  }
  return keys;
}

test('the catalog names every helper the spectra prop gives a component', () => {
  // The frame's own keys, plus the read API's (spread into the prop as `...api`).
  const prop = new Set(literalKeys(frame, 'const spectra = Object.freeze({'));
  for (const k of literalKeys(readapi, 'return Object.freeze({')) prop.add(k);
  const names = new Set(SPECTRA_HELPERS.map((h) => h.name));
  for (const k of prop) assert.ok(names.has(k), `spectra.${k} is on the prop but has no completion entry`);
  for (const n of names) assert.ok(prop.has(n), `completion entry spectra.${n} has no helper on the prop`);
});

test('the catalog names every piece under spectra.ui', () => {
  const ui = new Set(literalKeys(frame, 'ui: {'));
  const names = new Set(UI_PIECES.map((p) => p.name));
  assert.deepEqual([...names].sort(), [...ui].sort());
});

// The props a piece takes: the names in its component's $props() destructure.
function propsOf(src) {
  const m = src.match(/let \{([\s\S]*?)\} = \$props\(\);/);
  assert.ok(m, 'the component destructures $props()');
  // Comments inside the destructure carry commas of their own: drop them first, then split on the
  // commas that sit at the top level (a default such as `x = [1, 2]` keeps its own commas).
  const body = m[1].replace(/\/\*[\s\S]*?\*\//g, '').replace(/(^|\s)\/\/.*$/gm, '$1');
  const parts = [];
  let depth = 0;
  let cur = '';
  for (const ch of body) {
    if ('([{'.includes(ch)) depth++;
    else if (')]}'.includes(ch)) depth--;
    if (ch === ',' && depth === 0) {
      parts.push(cur);
      cur = '';
    } else cur += ch;
  }
  parts.push(cur);
  return parts
    .map((part) => part.trim().match(/^([\w$]+)/))
    .filter(Boolean)
    .map((x) => x[1]);
}

test('each ui piece documents every prop its component takes', () => {
  for (const piece of UI_PIECES) {
    const src = readFileSync(join(here, 'components', piece.name + '.svelte'), 'utf8');
    for (const prop of propsOf(src)) {
      if (prop === 'children') continue; // the doc says "children" once, for every piece with content
      const documented = new RegExp('\\b' + prop + '\\b').test(piece.doc);
      assert.ok(documented, `spectra.ui.${piece.name} takes ${prop} but its catalog entry does not say so`);
    }
  }
});

test('the context fields are the frame’s context keys', () => {
  // The mounting context the frame passes (matchId, steamId, round) is what the catalog offers.
  assert.deepEqual(CONTEXT_FIELDS.map((f) => f.name), ['matchId', 'steamId', 'round']);
});

test('completions follow the cursor: spectra., spectra.ui., context., and the top level', () => {
  const helpers = componentCompletions('  const x = spectra.');
  assert.ok(helpers.some((i) => i.label === 'metric'), 'spectra. offers the helpers');
  assert.ok(!helpers.some((i) => i.label === 'StatCard'), 'spectra. does not offer ui pieces');
  const ui = componentCompletions('<spectra.ui.');
  assert.deepEqual(ui.map((i) => i.label).sort(), UI_PIECES.map((p) => p.name).sort());
  assert.deepEqual(componentCompletions('context.').map((i) => i.label), ['matchId', 'steamId', 'round']);
  const top = componentCompletions('let y = ').map((i) => i.label);
  assert.ok(top.includes('spectra') && top.includes('context'));
});

test('a function helper inserts its call with the first parameter as a tab stop', () => {
  const metric = SPECTRA_HELPERS.find((h) => h.name === 'metric');
  assert.equal(metric.insert, 'metric($1)');
  assert.equal(metric.snippet, true);
  const dash = SPECTRA_HELPERS.find((h) => h.name === 'dash');
  assert.equal(dash.snippet, false, 'a value helper inserts plainly');
});

// Import completions: inside an import's braces the surface's names, after `from '` the one module.
test('import completions offer the surface names inside braces, and the one module after from', async () => {
  const { componentCompletions } = await import('./editor/helperCatalog.js');
  const names = componentCompletions("import { ErrorB").map((i) => i.label);
  assert.ok(names.includes('ErrorBanner'), 'a shared component is offered');
  assert.ok(names.includes('fmt1'), 'an app helper is offered');
  assert.equal(componentCompletions("import X from '")[0].label, 'spectra/helpers');
  assert.equal(componentCompletions("import { fmt1 } from 'sp")[0].label, 'spectra/helpers');
});

// The raw service reads are not import names. A built-in and a user component read stored data through
// the same owned read API (spectra.getMatch, spectra.listMetrics, …, readapi.js), so the import list
// carries none of them, and the helper barrel does not export one.
const RAW_DATA_READS = [
  'getHeatmap', 'getHeatmapKD', 'getUserHeatmap', 'getUserZoneValues', 'getCareerHeatmap', 'getMapHeatmap', 'getZoneValues', 'getCareerZoneValues', 'getMapZoneValues', 'getCareerTrend', 'getProfile', 'getProfileClutches',
  'getClutches', 'getKillTags', 'getMatch', 'getScoreboard', 'getRounds', 'getMetricComputeState',
  'getMetricValuesForMatch', 'getPlayerRefs', 'listMapNames', 'listMetrics', 'listPlayers',
  'listReportTemplates', 'renderReport', 'metricsByMatch',
];

test('the import list offers no raw data read, and the removed names stay off it', () => {
  const offered = new Set(componentCompletions('import { ').map((i) => i.label));
  for (const n of RAW_DATA_READS) assert.ok(!offered.has(n), `${n} is not an import name`);
  for (const n of ['getEntitySummary', 'getProvenance', 'getVoicePresence']) assert.ok(!offered.has(n), `${n} is off the helper surface`);
});

// The owned compute-state read names its unit: the catalog says so, so an author never reads it unscoped.
test('the catalog entry for getMetricComputeState takes a scope and an id, and says an unscoped call is refused', () => {
  const entry = SPECTRA_HELPERS.find((h) => h.name === 'getMetricComputeState');
  assert.ok(entry, 'getMetricComputeState is listed');
  assert.equal(entry.detail, 'spectra.getMetricComputeState(scope, id)');
  assert.match(entry.doc, /refused/);
});

// The persistence cell's catalog entry must carry what an author acts on: the
// cell's shape, the per-session lifetime, and the component/context scoping
// that keeps two components and two contexts apart.
test('the catalog entry for state says the cell’s shape, its session lifetime and its scope', () => {
  const entry = SPECTRA_HELPERS.find((h) => h.name === 'state');
  assert.ok(entry, 'state is listed');
  assert.equal(entry.detail, 'spectra.state(name, initial)');
  assert.match(entry.doc, /get, set/);
  assert.match(entry.doc, /session only/);
  assert.match(entry.doc, /match, player or round/);
});

test('the owned reads are on the spectra prop and listed in the catalog', () => {
  const prop = new Set(literalKeys(readapi, 'return Object.freeze({'));
  const names = new Set(SPECTRA_HELPERS.map((h) => h.name));
  for (const n of RAW_DATA_READS.filter((n) => n !== 'metricsByMatch')) {
    assert.ok(prop.has(n), `spectra.${n} is the owned read on the prop`);
    assert.ok(names.has(n), `spectra.${n} has a completion entry`);
  }
});

test('the built-in import list (BUILTIN_HELPERS) names no raw data read', () => {
  for (const [key, def] of Object.entries(BUILTIN_HELPERS)) {
    for (const n of RAW_DATA_READS) assert.ok(!Object.hasOwn(def.names, n), `${key} lists the raw read ${n}`);
  }
});

test('the helper barrel exports no raw data read (errText is the one service name left)', () => {
  const barrel = ['helperdefs.js', 'builtinhelpers.js'].map((f) => readFileSync(join(here, f), 'utf8')).join('\n');
  const exportLines = barrel.split('\n').filter((l) => /^export\b/.test(l));
  for (const n of RAW_DATA_READS) {
    const hit = exportLines.find((l) => new RegExp('\\b' + n + '\\b').test(l));
    assert.equal(hit, undefined, `the barrel exports ${n}`);
  }
});

test('no built-in imports a raw data read from the surface or from services.js', () => {
  const root = join(here, 'builtins');
  // The walk covers builtins/reports (ReportsView) too; generated/ is the compiled copy of these sources.
  const files = readdirSync(root, { recursive: true })
    .map(String)
    .filter((f) => /\.(svelte|js)$/.test(f) && !f.startsWith('generated'));
  assert.ok(files.includes('reports/ReportsView.svelte'), 'the walk reaches the Reports built-in');
  for (const f of files) {
    const src = readFileSync(join(root, f), 'utf8');
    for (const line of src.split('\n').filter((l) => /^\s*import\b/.test(l))) {
      for (const n of RAW_DATA_READS) {
        assert.ok(!new RegExp('[{,\\s]' + n + '[,\\s}]').test(line), `${f} imports ${n}: ${line.trim()}`);
      }
    }
  }
});
