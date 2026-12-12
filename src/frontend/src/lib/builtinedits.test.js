import '../../test/compile-worker-node.mjs';
// builtinedits.test.js — editing builtins in place, restore to default and
// "use as my view". The pure checks:
//   (a) the generated source of each builtin is checked by the save gate;
//   (c) an edited builtin that fails the gate is refused with its line;
//   (f) the user guide describes editing, restore and use as my view.
// The render checks (b), (d), (e) are in test/builtin-edits.dom.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { checkComponentSource } from './componentruntime/compile.js';
import { gateComponentSave, refusalText } from './componentruntime/savegate.js';
import { parseProps, placedEntries } from './componentruntime/placementrows.js';
import { PANEL_SOURCES, PANEL_DIRS } from './builtins/generated/sources.js';
import { BUILTIN_HELPERS } from './componentruntime/compile.js';
import { BUILTIN_COMPONENTS, builtinShippedSource, builtinSourceDir } from './componentbuiltins.js';
import { listDocs } from './docs/registry.js';
import './docs/manuals/index.js'; // registers the guide tabs (one document per tab)
import { generate, OUT_FILE, panelRegistry } from '../../scripts/gen-builtin-sources.mjs';

// Every section of every guide tab — the guide's prose the (f) checks read.
const guideSections = () => listDocs().flatMap((d) => d.sections);

// (a) every builtin the Component builder lists passes the save gate.
test('(a) each listed builtin source compiles through the save gate', async () => {
  assert.ok(BUILTIN_COMPONENTS.length > 0);
  for (const b of BUILTIN_COMPONENTS) {
    const r = await gateComponentSave(b.source, builtinSourceDir(b.id));
    assert.equal(r.ok, true, `${b.id}: ${refusalText(r)}`);
  }
});

// (a) every generated panel source compiles through the save gate under the
// built-in rules (ruling 45): its relative imports are curated helpers.
test('(a) each generated panel source compiles under the built-in rules', async () => {
  assert.equal(Object.keys(PANEL_SOURCES).length, 52, 'every compiled panel is embedded');
  for (const [id, src] of Object.entries(PANEL_SOURCES)) {
    const r = await checkComponentSource(src, 'Component.svelte', PANEL_DIRS[id]);
    assert.equal(r.ok, true, `${id}: ${r.message} (line ${r.line})`);
  }
});

// Every helper the built-in panels import is listed, and the built-in rules
// refuse a helper name the registry does not list (ruling 45).
test('(a) built-in imports are curated: spectra/helpers and its listed names only', async () => {
  const dir = 'src/lib/builtins/profile';
  const ok = await checkComponentSource(`<script>
  import { fmt1 } from 'spectra/helpers';
  let { spectra } = $props();
</script>
<p>{fmt1(1)}</p>`, 'Component.svelte', dir);
  assert.equal(ok.ok, true, ok.message);
  // An unlisted name is refused at its line.
  const name = await checkComponentSource(`<script>
  import { saveMetric } from 'spectra/helpers';
  let { spectra } = $props();
</script>
<p>x</p>`, 'Component.svelte', dir);
  assert.equal(name.ok, false);
  assert.equal(name.line, 2);
  assert.match(name.message, /cannot import saveMetric from/);
  // A relative app module is refused for a built-in as for a user component.
  const rel = await checkComponentSource(`<script>
  import { fmt1 } from '../../fmt.js';
  let { spectra } = $props();
</script>
<p>{fmt1(1)}</p>`, 'Component.svelte', dir);
  assert.equal(rel.ok, false);
  assert.equal(rel.line, 2);
});

// A user component takes the same surface as a built-in, and nothing else.
test('(a) a user component imports the listed helpers, and no relative path', async () => {
  const ok = await checkComponentSource(`<script>
  import { fmt1, ErrorBanner } from 'spectra/helpers';
  let { spectra } = $props();
</script>
<ErrorBanner>{fmt1(1)}</ErrorBanner>`);
  assert.equal(ok.ok, true, ok.message);
  const r = await checkComponentSource(`<script>
  import { fmt1 } from '../../fmt.js';
  let { spectra } = $props();
</script>
<p>{fmt1(1)}</p>`);
  assert.equal(r.ok, false);
  assert.equal(r.line, 2);
});

// The built-in modules that are not panels (helperdefs and the panel helper modules) import
// only the helper definitions, the Svelte runtime, and each other: never an app module by path.
test('(a) built-in helper modules import only helperdefs, svelte, and their own siblings', async () => {
  const { readdirSync, statSync } = await import('node:fs');
  const { join } = await import('node:path');
  const walk = (dir) => readdirSync(dir).flatMap((f) => {
    const p = join(dir, f);
    if (f === 'generated' || f === 'panels.js') return []; // panels.js is the registry, not a helper module
    return statSync(p).isDirectory() ? walk(p) : p.endsWith('.js') ? [p] : [];
  });
  const files = walk(new URL('./builtins/', import.meta.url).pathname);
  assert.ok(files.length > 0);
  for (const file of files) {
    const text = readFileSync(file, 'utf8');
    for (const m of text.matchAll(/(?:\bfrom\s+|\bimport\s*\(\s*|^\s*import\s+)'([^']+)'/gm)) {
      const spec = m[1];
      const ok = spec === 'svelte' || spec === 'spectra/helpers' || spec === '../../helperdefs.js' || /^\.\/[\w.\/-]+\.js$/.test(spec) || /^\.\.\/[\w.\/-]+\.js$/.test(spec) && !spec.startsWith('../../');
      assert.ok(ok, `${file} imports ${spec}: a built-in helper module imports only helperdefs.js, svelte, or a sibling`);
    }
  }
});

// No special privilege: a built-in helper module takes from helperdefs.js only the names
// BUILTIN_HELPERS lists, the same list a user component gets from spectra/helpers.
test('(a) built-in helper modules take only listed names from helperdefs.js', () => {
  const listed = new Set(Object.keys(BUILTIN_HELPERS['src/lib/builtinhelpers.js'].names));
  const modules = [
    'builtins/profile/shared.js', 'builtins/reports/shared.js', 'builtins/match/panelhelpers.js',
    'builtins/match/combatdata.js', 'builtins/match/combatpanel.svelte.js', 'builtins/profile/splittable.svelte.js',
  ];
  for (const m of modules) {
    const text = readFileSync(new URL('./' + m, import.meta.url), 'utf8');
    for (const im of text.matchAll(/import\s*\{([^}]*)\}\s*from\s*'[^']*helperdefs\.js'/g)) {
      for (const p of im[1].split(',').map((x) => x.trim()).filter(Boolean)) {
        const name = p.split(/\s+as\s+/)[0];
        assert.ok(listed.has(name), `${m} imports ${name} from helperdefs.js, which BUILTIN_HELPERS does not list`);
      }
    }
  }
});

// The curated surface: every listed name is exported by its module (read from
// the module's source, since the modules themselves need the Wails bindings).
test('(a) every curated helper name is exported by its module', () => {
  for (const [key, h] of Object.entries(BUILTIN_HELPERS)) {
    if (key.startsWith('bindings/') || key.endsWith('.svelte')) continue;
    // The barrel re-exports helperdefs.js: a name counts as exported by either file.
    const text = readFileSync(new URL('../../' + key, import.meta.url), 'utf8') + (key === 'src/lib/builtinhelpers.js' ? readFileSync(new URL('./helperdefs.js', import.meta.url), 'utf8') : '');
    for (const name of Object.keys(h.names)) {
      if (name === '*' || name === 'default') continue;
      const exported = new RegExp(`export\\s+(const|let|function|async function|class)\\s+${name}\\b|export\\s*\\{[^}]*\\b${name}\\b`).test(text);
      assert.ok(exported, `${key} does not export ${name}`);
    }
  }
});

test('(a) the builtin shipped source is the text the build embedded', () => {
  for (const b of BUILTIN_COMPONENTS) assert.equal(builtinShippedSource(b.id), b.source);
  for (const id of Object.keys(PANEL_SOURCES)) assert.equal(builtinShippedSource(id), PANEL_SOURCES[id]);
  assert.equal(builtinShippedSource('builtin-no-such-thing'), null);
});

// The generator writes the module the app imports: the file on disk is the
// generator's output, and the registry maps every panel to a real .svelte file.
test('the generated module is the generator output', async () => {
  assert.equal(readFileSync(OUT_FILE, 'utf8'), await generate(), 'run npm run build (regenerates sources.js)');
  const reg = panelRegistry(readFileSync(new URL('./builtins/panels.js', import.meta.url), 'utf8'));
  assert.equal(reg.length, 52);
  for (const { id, file } of reg) assert.ok(file.endsWith('.svelte') && id.length > 0, id);
});

// (c) an edited builtin that fails the save gate is refused with its line.
test('(c) an edit that fails the save gate is refused with its line', async () => {
  const broken = '<script>\n  let x = ;\n</script>\n<p>{x}</p>';
  const r = await gateComponentSave(broken);
  assert.equal(r.ok, false);
  assert.equal(r.line, 2);
  assert.match(refusalText(r), /^Line 2: /);
  // Legacy syntax is refused at its own line too (runes-only).
  const legacy = await gateComponentSave('<script>\n  export let x = 1;\n</script>\n<p>{x}</p>');
  assert.equal(legacy.ok, false);
  assert.equal(legacy.line, 2);
});

// The placement rows a surface mounts: stored order, hidden rows out, props
// read as an object, a malformed props value read as none.
test('placements: rows mount in order, hidden rows are not mounted', () => {
  const entries = placedEntries([
    { component: 'match-rounds', props: '{"compact":true}', hidden: false },
    { component: 'ghost', props: '', hidden: true },
    { component: 'match-overview', props: 'not json', hidden: false },
  ]);
  assert.deepEqual(
    entries.map((e) => [e.component, e.props]),
    [
      ['match-rounds', { compact: true }],
      ['match-overview', {}],
    ],
  );
  assert.deepEqual(placedEntries([]), []);
  assert.deepEqual(parseProps('[1]'), {});
});

// (f) the guide describes editing a builtin, restore to default and use as
// my view, in the user's words (no table or component-id terms).
test('(f) the guide describes editing, restore to default and use as my view', () => {
  const section = guideSections().find((s) => s.id === 'component-builder');
  assert.ok(section, 'the Component builder guide section exists');
  const text = section.blocks;
  assert.match(text, /Restore to default/);
  assert.match(text, /Use as my/);
  assert.match(text, /edit/i);
  for (const term of ['layout_placements', 'builtin_overrides', 'components table', 'surface_', 'builtin-']) {
    assert.ok(!text.includes(term), `the guide must not name ${term}`);
  }
});

// (f) for C5h (owner ruling 44): the guide describes editing a builtin report,
// editing a builtin metric, and restore to default, in the user's domain.
test('C5h (f): the guide describes editing a builtin report and metric, and restore to default', () => {
  const all = guideSections();
  const metric = all.find((s) => s.id === 'metric-builder');
  const report = all.find((s) => s.id === 'reports-builder');
  assert.ok(metric && report, 'the metric and report builder guide sections exist');
  assert.match(metric.blocks, /Built-in metrics are edited in place/);
  assert.match(metric.blocks, /\*\*Expression\*\*/);
  assert.match(metric.blocks, /\*\*Restore to default\*\*/);
  assert.match(report.blocks, /Built-in templates are edited in place/);
  assert.match(report.blocks, /\*\*Template body\*\*/);
  assert.match(report.blocks, /\*\*Restore to default\*\*/);
  // The copy stays in the user's domain: no table, column or storage terms
  // in the built-in edit paragraphs.
  const paragraph = (text, lead) => {
    const start = text.indexOf(lead);
    return text.slice(start, text.indexOf('\n\n', start));
  };
  const edits = [
    paragraph(metric.blocks, 'Built-in metrics are edited in place'),
    paragraph(report.blocks, 'Built-in templates are edited in place'),
  ];
  for (const text of edits) {
    for (const term of ['table', 'column', 'override', 'builtin_overrides', 'SQL']) {
      assert.ok(!text.includes(term), `the built-in edit copy must not name ${term}`);
    }
  }
});

// (d) owner ruling 50: an edited builtin wears the Edited chip wherever the
// Builder lists it. The copy lives in the strings catalog, and each view
// renders it from there (no literal chip text in the view).
test('(d) the Edited chip copy is in the catalog and each builder renders it from there', async () => {
  const S = await import('./strings/index.js');
  const dir = new URL('.', import.meta.url);
  // One spelling for every builder: the shared chip copy lives in common (lib/strings/common.js).
  assert.equal(typeof S.common.chipEdited, 'string', 'common.chipEdited is in the catalog');
  assert.ok(S.common.chipEdited.trim().length > 0, 'common.chipEdited is not empty');
  assert.equal(typeof S.common.chipEditedTitle, 'string', 'common.chipEditedTitle is in the catalog');
  for (const file of ['views/ComponentBuilder.svelte', 'views/ReportsBuilder.svelte', 'views/Builder.svelte']) {
    const text = readFileSync(new URL(file, dir), 'utf8');
    assert.ok(text.includes('S.common.chipEdited'), `${file} renders the chip from the catalog`);
    assert.ok(!text.includes('>edited<'), `${file} carries no literal chip text`);
  }
  assert.ok(
    readFileSync(new URL('views/Builder.svelte', dir), 'utf8').includes('{#if m.edited}'),
    'the metric list row shows the chip for an edited metric',
  );
});
