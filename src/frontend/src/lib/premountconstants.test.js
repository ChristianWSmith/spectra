// premountconstants.test.js — the pre-mount steps are constants, defined once (lib/warm.js),
// with the decided values, reach the builtins through the curated surface, and no surface
// keeps a copy of its own. The source is read as text (the views need the Wails bindings).
//   (a) warm.js exports PREMOUNT_TAB_STEP_MS = 150 and PREMOUNT_SUBTAB_STEP_MS = 250;
//   (b) the curated surface (builtinhelpers.js, the compile.js allowlist) lists both;
//   (c) MatchTabs and PlayerProfile define no local step, and use the constants;
//   (d) PlayerProfile's sub-tab ids are ProfileView's ids (SUBS), in order.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const read = (rel) => readFileSync(new URL('./' + rel, import.meta.url), 'utf8');
const stripComments = (s) => s.replace(/\/\*[\s\S]*?\*\//g, '').replace(/^\s*\/\/.*$/gm, '');

test('(a) warm.js exports the decided pre-mount steps', () => {
  const warm = read('warm.js');
  assert.match(warm, /export const PREMOUNT_TAB_STEP_MS = 150;/);
  assert.match(warm, /export const PREMOUNT_SUBTAB_STEP_MS = 250;/);
  assert.match(warm, /export const WARM_STEP_MS = 150;/);
});

test('(b) the curated surface lists and exports both steps', () => {
  const barrel = read('builtinhelpers.js');
  assert.match(barrel, /export \{ PREMOUNT_TAB_STEP_MS, PREMOUNT_SUBTAB_STEP_MS \} from '\.\/warm\.js';/);
  const compile = read('componentruntime/compile.js');
  assert.match(compile, /^\s+PREMOUNT_TAB_STEP_MS: '/m);
  assert.match(compile, /^\s+PREMOUNT_SUBTAB_STEP_MS: '/m);
});

test('(c) MatchTabs and PlayerProfile define no local step; they use the constants', () => {
  const match = stripComments(read('builtins/match/MatchTabs.svelte'));
  const profile = stripComments(read('views/PlayerProfile.svelte'));
  for (const [name, src] of [['MatchTabs', match], ['PlayerProfile', profile]]) {
    assert.ok(!/\bPREMOUNT_STEP_MS\b/.test(src), `${name} still names PREMOUNT_STEP_MS`);
    assert.ok(!/const\s+PREMOUNT_\w*=\s*\d/.test(src), `${name} defines its own pre-mount step`);
    assert.ok(/\bPREMOUNT_TAB_STEP_MS\b/.test(src), `${name} does not use PREMOUNT_TAB_STEP_MS`);
    assert.ok(/\bPREMOUNT_SUBTAB_STEP_MS\b/.test(src), `${name} does not use PREMOUNT_SUBTAB_STEP_MS`);
  }
  assert.match(match, /PREMOUNT_TAB_STEP_MS, PREMOUNT_SUBTAB_STEP_MS \} from 'spectra\/helpers'/);
  assert.match(profile, /import \{ PREMOUNT_TAB_STEP_MS, PREMOUNT_SUBTAB_STEP_MS \} from '\.\.\/warm\.js'/);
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
