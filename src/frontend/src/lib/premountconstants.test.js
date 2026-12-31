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
  assert.match(barrel, /export \{ staggerWarm, warmGap, runWhenInputIdle, createWarmQueue, enclosingWarmQueue \} from '\.\/warm\.js';/);
  const compile = read('componentruntime/compile.js');
  assert.match(compile, /^\s+staggerWarm: '/m);
  assert.match(compile, /^\s+warmGap: '/m);
  assert.match(compile, /^\s+runWhenInputIdle: '/m);
  assert.doesNotMatch(compile, /PREMOUNT_/);
});

test('(c) MatchTabs and PlayerProfile draw their tabs on TabGroup, no local walk or step', () => {
  const match = stripComments(read('builtins/match/MatchTabs.svelte'));
  const profile = stripComments(read('views/PlayerProfile.svelte'));
  for (const [name, src] of [['MatchTabs', match], ['PlayerProfile', profile]]) {
    assert.doesNotMatch(src, /PREMOUNT_|delayOf/, `${name} still names a fixed step`);
  }
  assert.match(match, /<TabGroup\b/, 'MatchTabs draws its tabs on TabGroup (the one walk)');
  assert.doesNotMatch(match, /staggerWarm|flushSync/, 'MatchTabs holds no walk of its own');
  // A built-in imports only spectra/helpers; the default flush lives in warm.js.
  assert.doesNotMatch(match, /import \{[^}]*flushSync[^}]*\} from 'svelte'/, 'MatchTabs no longer imports flushSync');
  // PlayerProfile's walk is TabGroup's (the one primitive), so it names no stagger of its own.
  assert.match(profile, /<TabGroup\b/, 'PlayerProfile draws its tabs on TabGroup');
  assert.doesNotMatch(profile, /staggerWarm|flushSync/, 'PlayerProfile holds no walk of its own');
});

test('(d) the profile sub-tab ids live once, in PlayerProfile PROFILE_TABS; ProfileView keeps no list', () => {
  const profile = stripComments(read('views/PlayerProfile.svelte'));
  assert.doesNotMatch(profile, /PROFILE_SUB_IDS/, 'PlayerProfile still keeps a second sub-tab id list');
  const view = stripComments(read('builtins/profile/ProfileView.svelte'));
  assert.doesNotMatch(view, /const SUBS = \{/, 'ProfileView keeps no SUBS map');
});

// The expandable-row tables pace their detail rows on the same adaptive gap, never a
// step of their own.
test('(e) the expandable-row tables pace on the shared adaptive gap', () => {
  const match = stripComments(read('builtins/match/MatchRounds.svelte'));
  const econ = stripComments(read('builtins/econ/EconRounds.svelte'));
  assert.doesNotMatch(match, /PREMOUNT_|\bstepMs\b/, 'MatchRounds still names a fixed step');
  assert.doesNotMatch(econ, /PREMOUNT_|\bstepMs\b/, 'EconRounds still names a fixed step');
  // The row tables hand their warms to the enclosing TabGroup's queue (one walk per view): they run no
  // walk and no gap of their own.
  assert.match(match, /enclosingWarmQueue\(\)/, 'MatchRounds pushes its detail warms into the enclosing queue');
  assert.match(econ, /enclosingWarmQueue\(\)/, 'EconRounds pushes its gear warms into the enclosing queue');
  assert.doesNotMatch(match, /\bstaggerWarm\b|\bwarmGap\b|\brunWhenInputIdle\b/, 'MatchRounds runs no walk of its own');
  assert.doesNotMatch(econ, /\bstaggerWarm\b|\bwarmGap\b/, 'EconRounds runs no walk of its own');
  assert.doesNotMatch(econ, /from 'svelte'/, 'EconRounds imports nothing from svelte (default flush in warm.js)');
});
