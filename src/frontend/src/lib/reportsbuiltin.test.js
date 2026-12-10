// The Reports and Explorer builtins: the pure export
// helpers, and the guard that no panel reads a retired preference (ruling 33).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { registerHooks } from 'node:module';
import { installEsmDirHook } from '../../test/esm-dir-hook.mjs';
import { installRuneModuleHook } from '../../test/rune-module-hook.mjs';

// reports/shared.js reads its helpers through builtinhelpers.js, which re-exports services.js: the
// bindings directory is stood in for (as services-cache.test.js does) and resolved through the hook.
installEsmDirHook();
// viewstate.svelte.js holds a $state rune: compile it for node (see the hook's header).
installRuneModuleHook();
const stub = (name) => new URL(`../../test/stubs/${name}`, import.meta.url).href;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === '@wailsio/runtime') return { url: stub('wails-runtime.mjs'), shortCircuit: true };
    if (specifier.includes('bindings/github.com')) return { url: stub('bindings.mjs'), shortCircuit: true };
    return nextResolve(specifier, context);
  },
});
const { findTemplate, reportFilename, targetReady, profileReportTemplates, mapReportTemplates, scopeReportTemplates } = await import('./builtins/reports/shared.js');

const here = dirname(fileURLToPath(import.meta.url));

test('findTemplate returns the selected row or null', () => {
  const list = [{ id: 'a' }, { id: 'b' }];
  assert.deepEqual(findTemplate(list, 'b'), { id: 'b' });
  assert.equal(findTemplate(list, 'z'), null);
  assert.equal(findTemplate(undefined, 'a'), null);
});

test('reportFilename slugs the title and names the target; every report is Markdown', () => {
  const tpl = { title: 'Match Summary!', scope: 'match' };
  assert.equal(reportFilename(tpl, { matchId: 7, steamId: '' }), 'match-summary-match-7.md');
  const career = { title: 'Career card', scope: 'profile' };
  assert.equal(reportFilename(career, { matchId: 7, steamId: '765' }), 'career-card-765.md');
  const mapTpl = { title: 'Map report', scope: 'map' };
  assert.equal(reportFilename(mapTpl, { matchId: 7, steamId: '', mapName: 'de_ancient' }), 'map-report-de_ancient.md');
});

test('targetReady gates the save button on the template target (match, profile or map scope)', () => {
  assert.equal(targetReady(null, { matchId: 1, steamId: '', mapName: 'de_ancient' }), false);
  assert.equal(targetReady({ scope: 'profile' }, { matchId: 1, steamId: '', mapName: 'de_ancient' }), false);
  assert.equal(targetReady({ scope: 'profile' }, { matchId: 0, steamId: '765' }), true);
  assert.equal(targetReady({ scope: 'match' }, { matchId: 0, steamId: '', mapName: 'de_ancient' }), false);
  assert.equal(targetReady({ scope: 'match' }, { matchId: 1, steamId: '' }), true);
  assert.equal(targetReady({ scope: 'map' }, { matchId: 1, steamId: '765' }), false);
  assert.equal(targetReady({ scope: 'map' }, { matchId: 0, steamId: '', mapName: 'de_ancient' }), true);
});

test('the scope filter offers one surface the templates of its own scope', () => {
  const list = [
    { id: 'match.md', scope: 'match' },
    { id: 'map.md', scope: 'map' },
    { id: 'profile.md', scope: 'profile' },
  ];
  assert.deepEqual(profileReportTemplates(list).map((t) => t.id), ['profile.md']);
  assert.deepEqual(mapReportTemplates(list).map((t) => t.id), ['map.md']);
  assert.deepEqual(scopeReportTemplates(list, 'match').map((t) => t.id), ['match.md']);
  assert.deepEqual(mapReportTemplates(undefined), []);
});

// The retired preferences (owner ruling 33): metric ordering, hiding, the
// overview and economy pins, and the transposed scoreboard. A panel of the
// Reports or Explorer builtin must not read any of them.
const RETIRED = [
  'metric_order_',
  'metric_hidden_',
  'metric_pins_overview',
  'metric_economy',
  'scoreboard_starts_transposed',
  'readOrder',
  'writeOrder',
  'readHidden',
  'readOverviewPins',
  'readEconomyPins',
  'readStartsTransposed',
  'ORDER_KEYS',
  'HIDDEN_KEYS',
  'STARTS_TRANSPOSED_KEY',
  'ECONOMY_KEY',
  'OVERVIEW_PINS_KEY',
];

function sourcesIn(dir) {
  return readdirSync(dir)
    .filter((f) => f.endsWith('.svelte') || f.endsWith('.js'))
    .map((f) => [join(dir, f), readFileSync(join(dir, f), 'utf8')]);
}

test('no Reports panel reads a retired preference', () => {
  const files = [
    ...sourcesIn(join(here, 'builtins', 'reports')),
    [join(here, 'views', 'Reports.svelte'), readFileSync(join(here, 'views', 'Reports.svelte'), 'utf8')],
  ];
  const hits = [];
  for (const [file, src] of files) {
    for (const key of RETIRED) if (src.includes(key)) hits.push(`${file}: ${key}`);
  }
  assert.deepEqual(hits, []);
});

// The Reports view reads no compute state and no metric catalog: its stats
// appendix (the only consumer) is retired (owner ruling, 2026-12-03). A
// template's target is the match or the Profile's player, nothing else.
test('ReportsView reads no compute state and no metric catalog (the appendix is retired)', () => {
  const src = readFileSync(join(here, 'builtins', 'reports', 'ReportsView.svelte'), 'utf8');
  assert.equal(src.includes('getMetricComputeState'), false, 'no compute-state read in the Reports view');
  assert.equal(src.includes('listMetrics'), false, 'no metric catalog read in the Reports view');
  assert.equal(src.includes('getRounds'), false, 'no round read: the round scope is retired');
});
