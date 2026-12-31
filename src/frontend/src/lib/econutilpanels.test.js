import '../../test/compile-worker-node.mjs';
// econutilpanels.test.js — the Economy and Utility views as builtin components
// The contract:
//   - each view is a composer plus the panels it mounts, every id in the
//     reserved builtin namespace, registered in the compiled registry, and every
//     child a composer names is registered;
//   - every source passes the save-time check (runes, valid syntax);
//   - each panel reads through `context` (the mount's match);
//   - each panel imports only the curated helper surface: the strings catalog
//     and the names BUILTIN_HELPERS lists for the helper surface (spectra/helpers);
//   - no panel and no Match view code reads a retired preference (ruling 33):
//     the order/hidden keys, the transposed shape, and the economy readers.
//     Comments are stripped first.
//   - no panel reads the per-round player_round_stats.deaths column (F3 removes
//     it): the per-round deaths come from the stored metric raw_player_round_deaths.
// The rendered values are pinned by test/econ-util-panels.dom.mjs.
//
// Run: node --test src/lib/econutilpanels.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { BUILTIN_COMPONENTS, builtinById, builtinShippedSource, builtinSourceDir, isBuiltinId } from './componentbuiltins.js';
import { BUILTIN_HELPERS } from './componentruntime/compile.js';
import { gateComponentSave } from './componentruntime/savegate.js';

const HERE = path.dirname(fileURLToPath(import.meta.url));

const ECONOMY = ['match-economy-overview', 'match-economy-rounds-view', 'match-economy-curve', 'match-economy-cards', 'match-economy-rounds'];
const UTILITY = ['match-utility-charts-view', 'match-utility-log-view', 'match-utility-summary', 'match-utility-log', 'match-utility-damage', 'match-utility-blind', 'match-utility-smokes'];
const COMPOSERS = ['match-economy-overview', 'match-economy-rounds-view', 'match-utility-charts-view', 'match-utility-log-view'];
const PANELS = [...ECONOMY, ...UTILITY];

// The retired keys and readers.
const RETIRED = [
  'scoreboard_starts_transposed',
  'metric_order_',
  'metric_pins_',
  'metric_hidden_',
  'metric_economy',
  'spectra:pinned-metrics',
  'spectra:pinned-profile-metrics',
  'readOrder',
  'readHidden',
  'readStartsTransposed',
  'readOverviewPins',
  'readEconomyPins',
  'resolvePins',
  'localStorage',
];

// stripComments removes block, HTML and line comments (a comment that names a
// retired key is prose, not a read). The panels hold no URL, so `//` is a comment.
function stripComments(src) {
  return src
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .split('\n')
    .map((line) => line.replace(/(^|\s)\/\/.*$/, '$1'))
    .join('\n');
}

const sourceOf = (id) => builtinShippedSource(id);

test('the Economy and Utility views are builtins: a composer and its panels each', () => {
  assert.equal(ECONOMY.length, 5, 'Economy: two content groups (overview: curve and cards; rounds), and the rounds panel');
  assert.equal(UTILITY.length, 7, 'Utility: charts and log content groups, summary, log panel, damage, blind, smokes');
  for (const id of PANELS) {
    assert.ok(isBuiltinId(id), `${id} is in the builtin namespace`);
    assert.ok(BUILTIN_COMPONENTS.some((b) => b.id === id), `${id} is in the builtin registry`);
    assert.ok(builtinById(id), `${id} resolves`);
    assert.ok(sourceOf(id), `${id} has shipped source`);
  }
});

test('the view files are Svelte components under builtins/econ and builtins/util', () => {
  const files = [...readdirSync(path.join(HERE, 'builtins', 'econ')), ...readdirSync(path.join(HERE, 'builtins', 'util'))];
  for (const f of ['EconOverview.svelte', 'EconRoundsView.svelte', 'EconCurve.svelte', 'EconCards.svelte', 'EconRounds.svelte', 'UtilCharts.svelte', 'UtilLogView.svelte', 'UtilLog.svelte', 'UtilBars.svelte']) {
    assert.ok(files.includes(f), `${f} exists`);
  }
});

test('every child a composer mounts is a registered builtin', () => {
  for (const id of COMPOSERS) {
    const names = [...sourceOf(id).matchAll(/spectra\.Child\s+name="([^"]+)"/g)].map((m) => m[1]);
    assert.ok(names.length >= 1, `${id} mounts its panels`);
    for (const name of names) {
      assert.ok(builtinById(name), `${id} mounts ${name}, which is not registered`);
    }
  }
});

test('every source passes the save-time check (runes, valid syntax)', async () => {
  for (const id of PANELS) {
    const gate = await gateComponentSave(sourceOf(id), builtinSourceDir(id));
    assert.equal(gate.ok, true, `${id}: ${gate.message}`);
  }
});

test('every panel reads through context', () => {
  for (const id of PANELS) {
    assert.match(sourceOf(id), /let \{[\s\S]*?\bcontext\b[\s\S]*?\} = \$props\(\);/, `${id} takes context as a prop`);
  }
});

test('every import is on the curated surface (spectra/helpers, and only its listed names)', () => {
  const key = 'src/lib/builtinhelpers.js';
  const helperNames = Object.keys(BUILTIN_HELPERS[key].names);
  for (const id of PANELS) {
    const code = stripComments(sourceOf(id));
    for (const m of code.matchAll(/^\s*import\s+(\*\s+as\s+\w+|\{[^}]*\})\s+from\s+'([^']+)';/gm)) {
      const [, clause, spec] = m;
      assert.equal(spec, 'spectra/helpers', `${id} imports ${spec}: a built-in imports only spectra/helpers`);
      if (clause.startsWith('* as')) continue;
      for (const name of clause.slice(1, -1).split(',').map((x) => x.trim()).filter(Boolean)) {
        const bare = name.split(/\s+as\s+/)[0];
        assert.ok(helperNames.includes(bare), `${id} imports ${bare}, which BUILTIN_HELPERS does not list`);
      }
    }
  }
});

test('no panel reads a retired preference (ruling 33, grep)', () => {
  for (const id of PANELS) {
    const code = stripComments(sourceOf(id));
    for (const key of RETIRED) {
      assert.ok(!code.includes(key), `${id} reads the retired key or helper ${key}`);
    }
  }
  for (const file of ['builtinhelpers.js', 'helperdefs.js']) {
    const code = stripComments(readFileSync(path.join(HERE, file), 'utf8'));
    for (const key of RETIRED) {
      assert.ok(!code.includes(key), `${file} holds the retired key or helper ${key}`);
    }
  }
});

test('the Match view names no retired preference and no economy or utility view file', () => {
  const view = readFileSync(path.join(HERE, 'builtins', 'match', 'MatchTabs.svelte'), 'utf8');
  for (const key of RETIRED) {
    assert.ok(!view.includes(key), `MatchTabs.svelte still names ${key}`);
  }
});

test('no panel reads the per-round deaths column (F3); deaths are the stored metric', () => {
  for (const id of PANELS) {
    const code = stripComments(sourceOf(id));
    assert.ok(!/player_round_stats/.test(code), `${id} reads player_round_stats`);
    assert.ok(!/\.deaths\b/.test(code), `${id} reads a per-round deaths field`);
  }
  assert.match(sourceOf('match-economy-rounds'), /metric(AsReady)?\('match_round_side_deaths'/, 'the rounds panel reads the stored match-grain side deaths');
});

test('the Economy overview cards read the stored team-keyed buy-class metrics by name', () => {
  const cards = sourceOf('match-economy-cards');
  for (const name of ['team_buy_class_win_rate', 'team_buy_class_rounds', 'team_buy_class_avg_equip']) {
    assert.ok(cards.includes(`'${name}'`), `cards read ${name}`);
  }
  for (const name of ['avg_equip_gap', 'team_lost_equip', 'team_force_wins', 'team_pistol_won']) {
    assert.ok(!cards.includes(`'${name}'`), `cards no longer read ${name}`);
  }
  for (const name of ['team_role_win_rate', 'team_role_rounds', 'team_role_wins']) {
    assert.ok(cards.includes(`'${name}'`), `cards read ${name}`);
  }
});

test('the Economy composer owns no card set: the cards panel does', () => {
  assert.ok(!sourceOf('match-economy-overview').includes('pistol_hold'), 'the overview loads rows only');
});

// The pair alignment rules are scoped: a rule on `.econ-table` never matches, because the class
// is passed to DataTable and the <table> it renders has no scope class. The rules name the table
// by `.data-table` (the cells carry the scope class themselves).
test('the Economy rounds pair alignment is scoped to a class the table has', async () => {
  const { compile } = await import('svelte/compiler');
  const css = compile(sourceOf('match-economy-rounds'), { generate: 'client', css: 'external', runes: true, filename: 'EconRounds.svelte' }).css.code;
  const pairRules = css.split('}').filter((r) => /econ-col-(left|right)\b/.test(r) && r.includes('text-align'));
  assert.ok(pairRules.length >= 2, 'the pair alignment rules are in the component');
  for (const r of pairRules) {
    assert.ok(!r.includes('.econ-table'), `a pair rule names a class the table does not carry: ${r.trim()}`);
    assert.ok(r.includes('.data-table'), `a pair rule names the table DataTable renders: ${r.trim()}`);
  }
});
