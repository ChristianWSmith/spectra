// premountconstants.test.js — the pre-mount walks are paced by the adaptive warm gap
// (lib/warm.js), not by fixed millisecond steps: no PREMOUNT_*_STEP_MS constant is left,
// the walks reach the builtins through the curated surface, and no surface keeps a
// copy of its own. The source is read as text (the views need the Wails bindings).
//   (a) warm.js exports the adaptive pieces (nextWarmDelay, warmGap, staggerWarm) and no
//       PREMOUNT_* constant;
//   (b) the curated surface (builtinhelpers.js, the compile.js allowlist) lists them;
//   (c) MatchTabs and PlayerProfile walk on staggerWarm with flushSync as the flush, and
//       define no local step;
//   (d) PlayerProfile's sub-tab ids are ProfileView's ids (SUBS), in order;
//   (e) the expandable-row tables (MatchRounds, EconRounds) pace on the same gap.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const read = (rel) => readFileSync(new URL('./' + rel, import.meta.url), 'utf8');
const stripComments = (s) => s.replace(/\/\*[\s\S]*?\*\//g, '').replace(/^\s*\/\/.*$/gm, '');

test('(a) warm.js exports the adaptive gap and no fixed step', () => {
  const warm = read('warm.js');
  assert.doesNotMatch(warm, /PREMOUNT_\w*STEP_MS/);
  assert.doesNotMatch(warm, /WARM_STEP_MS/);
  assert.match(warm, /export function nextWarmDelay\(/);
  assert.match(warm, /export function warmGap\(/);
  assert.match(warm, /export function staggerWarm\(/);
  assert.match(warm, /export function runWhenInputIdle\(/);
});

test('(b) the curated surface lists and exports the adaptive walk', () => {
  const barrel = read('builtinhelpers.js');
  assert.match(barrel, /export \{ staggerWarm, warmGap, runWhenInputIdle \} from '\.\/warm\.js';/);
  const compile = read('componentruntime/compile.js');
  assert.match(compile, /^\s+staggerWarm: '/m);
  assert.match(compile, /^\s+warmGap: '/m);
  assert.match(compile, /^\s+runWhenInputIdle: '/m);
  assert.doesNotMatch(compile, /PREMOUNT_/);
});

test('(c) MatchTabs and PlayerProfile walk on staggerWarm, no local step', () => {
  const match = stripComments(read('builtins/match/MatchTabs.svelte'));
  const profile = stripComments(read('views/PlayerProfile.svelte'));
  for (const [name, src] of [['MatchTabs', match], ['PlayerProfile', profile]]) {
    assert.doesNotMatch(src, /PREMOUNT_|delayOf/, `${name} still names a fixed step`);
    assert.match(src, /staggerWarm\(queue, \{/, `${name} walks with the adaptive stagger`);
  }
  // A built-in imports only spectra/helpers; the default flush lives in warm.js.
  assert.doesNotMatch(match, /import \{[^}]*flushSync[^}]*\} from 'svelte'/, 'MatchTabs no longer imports flushSync');
  // PlayerProfile is a view, not a built-in, so it still passes its flush explicitly.
  assert.match(profile, /staggerWarm\(queue, \{\s*flush: flushSync,/, 'PlayerProfile flushes with flushSync');
});

test('(d) PlayerProfile pre-mounts the sub-tab ids ProfileView shows, in its order', () => {
  const view = stripComments(read('builtins/profile/ProfileView.svelte'));
  const block = view.match(/const SUBS = \{([\s\S]*?)\n  \};/);
  assert.ok(block, 'ProfileView has a SUBS map');
  const viewIds = {};
  for (const m of block[1].matchAll(/^\s{4}(\w+): \[([\s\S]*?)\],/gm)) {
    viewIds[m[1]] = [...m[2].matchAll(/id: '(\w+)'/g)].map((x) => x[1]);
  }
  const profile = stripComments(read('views/PlayerProfile.svelte'));
  const pb = profile.match(/const PROFILE_SUB_IDS = \{([\s\S]*?)\n  \};/);
  assert.ok(pb, 'PlayerProfile has PROFILE_SUB_IDS');
  const profileIds = {};
  for (const m of pb[1].matchAll(/(\w+): \[([^\]]*)\]/g)) {
    profileIds[m[1]] = [...m[2].matchAll(/'(\w+)'/g)].map((x) => x[1]);
  }
  assert.deepEqual(profileIds, viewIds);
});

// The expandable-row tables pace their detail rows on the same adaptive gap, never a
// step of their own.
test('(e) the expandable-row tables pace on the shared adaptive gap', () => {
  const match = stripComments(read('builtins/match/MatchRounds.svelte'));
  const econ = stripComments(read('builtins/econ/EconRounds.svelte'));
  assert.doesNotMatch(match, /PREMOUNT_|\bstepMs\b/, 'MatchRounds still names a fixed step');
  assert.doesNotMatch(econ, /PREMOUNT_|\bstepMs\b/, 'EconRounds still names a fixed step');
  assert.match(match, /warmGap\(costMs\)/, 'MatchRounds paces its walk with warmGap');
  assert.match(econ, /\bstaggerWarm\b/, 'EconRounds walks every round on the shared stagger walk');
  assert.doesNotMatch(econ, /from 'svelte'/, 'EconRounds imports nothing from svelte (default flush in warm.js)');
});
