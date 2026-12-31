import '../../test/compile-worker-node.mjs';
import { isBuiltinId } from './componentbuiltins.js';
// builtinpanels.test.js — the Profile view's panels as builtin components
// Three pins:
//   1. the registry (builtins/panels.js) names the Profile component and its
//      six panels, every id sits in the reserved builtin namespace, and each
//      id's component file exists;
//   2. no panel reads a retired preference: the order, hidden, economy,
//      transposed and localStorage keys, nor the readers of them. Comments are stripped
//      first, so a comment that names a retired key is not a read;
//   3. the surface the panels mount from (PlayerProfile.svelte) reads none of
//      them either.
// Run: node --test src/lib/builtinpanels.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const LIB = fileURLToPath(new URL('.', import.meta.url));
const PANEL_DIR = path.join(LIB, 'builtins', 'profile');

// The retired preference keys and the readers of them. A panel that names one
// of these in code reads a retired preference.
const RETIRED = [
  'metric_order_match',
  'metric_order_profile',
  'metric_order_overview',
  'metric_pins_overview',
  'metric_economy',
  'metric_hidden_match',
  'metric_hidden_profile',
  'scoreboard_starts_transposed',
  'spectra:pinned-metrics',
  'spectra:pinned-profile-metrics',
  'readOrder',
  'readHidden',
  'readOverviewPins',
  'readEconomyPins',
  'readStartsTransposed',
  'parseStoredPins',
  'localStorage',
  'GetPref',
  'getPref',
  'setPref',
];

// stripComments removes block comments, HTML comments and line comments. The
// panels hold no URL, so a `//` tail is always a comment.
function stripComments(src) {
  return src
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .split('\n')
    .map((line) => line.replace(/(^|\s)\/\/.*$/, '$1'))
    .join('\n');
}

const panelFiles = readdirSync(PANEL_DIR).filter((f) => f.endsWith('.svelte') || f.endsWith('.js'));
const registry = readFileSync(path.join(LIB, 'builtins', 'panels.js'), 'utf8');

test('the registry names the Profile, Reports, Match-tab, Economy and Utility components and their panels, all in the builtin namespace', () => {
  // The ids are the BUILTIN_PANELS keys: the BUILTIN_CHROME comment and values (bare, panel) are not ids.
  const panelsOnly = registry.split('// BUILTIN_CHROME declares')[0];
  const ids = [...panelsOnly.matchAll(/'([a-z][a-z0-9-]*)'/g)].map((m) => m[1]);
  assert.deepEqual(
    [...new Set(ids)].sort(),
    [
      'match-economy-overview',
      'match-economy-rounds-view',
      'match-economy-cards',
      'match-economy-curve',
      'match-economy-rounds',
      'match-combat-clutches',
      'match-combat-kill-tags',
      'match-trades',
      'match-duels',
      'match-duels-matrix',
      'match-aim-encounters',
      'match-aim-weapons',
      'match-round-grid',
      'match-heatmap',
      'match-zones',
      'match-overview',
      'match-rosters',
      'match-rounds',
      'match-scoreboard',
      'match',
      'profile-career',
      'profile-history',
      'profile-aim',
      'profile-aim-byweapon',
      'profile-openings',
      'profile-openings-bymatch',
      'profile-clutches',
      'profile-clutches-situations',
      'profile-utility',
      'profile-trades',
      'profile-economy',
      'profile-teammates',
      'profile-opponents',
      'profile-records',
      'profile-positioning',
      'profile-zones',
      'profile-maps',
      'profile-sides',
      'profile-trend',
      'profile',
      'profile-weapons',
      'match-reports',
      'match-utility-charts-view',
      'match-utility-log-view',
      'match-utility-blind',
      'match-utility-damage',
      'match-utility-smokes',
      'match-utility-log',
      'match-utility-summary',
      'map-view',
      'map-overview',
      'map-economy',
      'map-xvy',
      'map-heatmaps',
      'map-zones',
      'map-reports',
      'match-comms',
      'profile-comms',
      'map-comms',
    ].sort(),
  );
  for (const id of ids) assert.ok(isBuiltinId(id), `${id} carries the builtin prefix`);
});

test('every panel component the registry imports exists', () => {
  const imports = [...registry.matchAll(/from '\.\/(profile\/[A-Za-z]+\.svelte)'/g)].map((m) => m[1]);
  assert.equal(imports.length, 22, 'the registry imports the view and its twenty-one panels');
  for (const rel of imports) assert.ok(existsSync(path.join(LIB, 'builtins', rel)), `${rel} exists`);
});

test('no panel reads a retired preference key or its reader', () => {
  const hits = [];
  for (const f of panelFiles) {
    const code = stripComments(readFileSync(path.join(PANEL_DIR, f), 'utf8'));
    for (const key of RETIRED) if (code.includes(key)) hits.push(`${f}: ${key}`);
  }
  assert.deepEqual(hits, [], `retired preference reads in the Profile panels: ${hits.join('; ')}`);
  assert.ok(panelFiles.length >= 8, `walked only ${panelFiles.length} panel files — the scan is broken`);
});

test('the Profile surface reads no retired preference either', () => {
  const code = stripComments(readFileSync(path.join(LIB, 'views', 'PlayerProfile.svelte'), 'utf8'));
  const hits = RETIRED.filter((key) => code.includes(key));
  assert.deepEqual(hits, [], `retired preference reads in PlayerProfile.svelte: ${hits.join(', ')}`);
});
