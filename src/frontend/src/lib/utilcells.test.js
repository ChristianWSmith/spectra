// utilRowCells (lib/utilcells.js): the value cells of one utility grenade row, shared by the
// throw log's row (UtilLogRow) and the utility library's popup header (UtilityLibrary).
// Run: node --test src/lib/utilcells.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';
import { compileModule } from 'svelte/compiler';

// helperdefs.js reaches the generated Wails bindings (services.js) and rune modules (*.svelte.js,
// e.g. iconmanifest) that node cannot load as written: the test stubs the bindings and compiles
// the rune modules, as the bundler does.
const stub = (name) => new URL(`../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
  load(url, context, nextLoad) {
    if (url.startsWith('file:') && url.endsWith('.svelte.js') && url.includes('/src/lib/')) {
      const filename = new URL(url).pathname;
      const source = compileModule(readFileSync(filename, 'utf8'), { filename, generate: 'server' }).js.code;
      return { format: 'module', source, shortCircuit: true };
    }
    return nextLoad(url, context);
  },
});
const { utilRowCells } = await import('./utilcells.js');
const { DASH } = await import('./fmt.js');

const base = {
  kind: 'he',
  damage: 42,
  flashMsTotal: 0,
  affected: '[{"name":"a"},{"name":"b"}]',
  detZone: 'A Site',
  throwZone: 'T Spawn',
};

test('returns exactly the six value cells of the row', () => {
  const cells = utilRowCells(base);
  assert.deepEqual(Object.keys(cells).sort(), ['affected', 'blind', 'damage', 'detZone', 'kind', 'throwZone']);
});

test('formats a populated row: kind label, damage, affected count and zones', () => {
  const cells = utilRowCells(base);
  assert.equal(cells.kind, 'he');
  assert.equal(cells.damage, '42 dmg');
  assert.equal(cells.affected, '2 aff');
  assert.equal(cells.detZone, 'A Site');
  assert.equal(cells.throwZone, 'T Spawn');
});

test('blind time reads seconds from flashMsTotal, and a dash at zero', () => {
  assert.equal(utilRowCells({ ...base, flashMsTotal: 2500 }).blind, '2.5s');
  assert.equal(utilRowCells({ ...base, flashMsTotal: 0 }).blind, DASH);
});

test('zero damage and an empty or malformed affected list read a dash', () => {
  const cells = utilRowCells({ ...base, damage: 0, affected: '[]' });
  assert.equal(cells.damage, DASH);
  assert.equal(cells.affected, DASH);
  assert.equal(utilRowCells({ ...base, affected: 'not json' }).affected, DASH);
  assert.equal(utilRowCells({ ...base, affected: null }).affected, DASH);
});

test('missing zones read a dash', () => {
  const cells = utilRowCells({ ...base, detZone: '', throwZone: undefined });
  assert.equal(cells.detZone, DASH);
  assert.equal(cells.throwZone, DASH);
});

test('kind label follows the grenade names (molotov reads fire)', () => {
  assert.equal(utilRowCells({ ...base, kind: 'molotov' }).kind, 'fire');
  assert.equal(utilRowCells({ ...base, kind: 'flash' }).kind, 'flash');
});

test('the popup header and the throw-log row both read their cells through utilRowCells', () => {
  // Both consumers must import the one helper, so the header and the row cannot format a throw differently.
  for (const file of ['components/UtilLogRow.svelte', 'views/UtilityLibrary.svelte']) {
    const src = readFileSync(new URL(`./${file}`, import.meta.url), 'utf8');
    assert.match(src, /import \{ utilRowCells \} from '[./]+utilcells\.js'/, file);
    assert.match(src, /utilRowCells\(/, file);
  }
});
