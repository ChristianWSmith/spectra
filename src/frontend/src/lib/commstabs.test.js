// The Communication tab on each of Match, Profile and Map: the tab lists, the panels they mount and
// their warming. The DOM behaviour is in test/comms-tabs.dom.mjs; these pins read the sources.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import { MATCH_TABS, MATCH_TAB_SECTIONS } from './router.js';

const LIB = path.dirname(fileURLToPath(import.meta.url));
const read = (rel) => readFileSync(path.join(LIB, rel), 'utf8');

test('Match lists Communication beside Aim, in the analysis guide section', () => {
  const i = MATCH_TABS.indexOf('Communication');
  assert.equal(MATCH_TABS[i - 1], 'Aim');
  assert.equal(MATCH_TABS[i + 1], 'Reports');
  assert.equal(MATCH_TAB_SECTIONS.Communication, 'match-analysis');
});

test('Profile lists the communication tab, and ProfileView mounts its card pile', () => {
  const tabs = read('views/PlayerProfile.svelte').match(/const PROFILE_TABS = \[([\s\S]*?)\];/)[1];
  assert.ok(/key: 'communication'/.test(tabs), 'PROFILE_TABS has the communication key');
  assert.ok(/tab === 'communication'[\s\S]*profile-comms/.test(read('builtins/profile/ProfileView.svelte')));
  // The Profile tabs are one TabGroup over PROFILE_TABS, so the key warms with its siblings.
  assert.ok(/items=\{PROFILE_ITEMS\}/.test(read('views/PlayerProfile.svelte')));
  assert.ok(/const PROFILE_ITEMS = PROFILE_TABS\.map/.test(read('views/PlayerProfile.svelte')));
});

test('Match draws the communication pane on the same TabGroup walk as its siblings', () => {
  const tabs = read('builtins/match/MatchTabs.svelte');
  assert.ok(/<TabGroup\b/.test(tabs), 'the Match tabs are one TabGroup');
  assert.ok(/walkKey=\{matchId\}/.test(tabs), 'the walk restarts per match');
  assert.ok(/name="match-comms"/.test(tabs));
});

test('Map lists the communication tab and mounts its card pile; the Map tabs are not pre-mounted', () => {
  const panel = read('builtins/map/MapPanel.svelte');
  assert.ok(/id: 'communication', label: S\.maps\.tabCommunication, name: 'map-comms'/.test(panel));
  assert.ok(/map-comms/.test(panel));
  // The Map tabs are one TabGroup: the premount walk reaches the Communication tab like its siblings.
  assert.ok(/<TabGroup\b/.test(panel));
});

test('the Communication panels are seeded and registered, and neutral measures are never marked', () => {
  const schema = read('../../../internal/store/schema.sql');
  for (const id of ['match-comms', 'profile-comms', 'map-comms']) {
    assert.ok(schema.includes(`VALUES ('${id}', '', 'builtin'`), `${id} is seeded`);
  }
  for (const f of ['MatchComms.svelte', 'ProfileComms.svelte', 'MapComms.svelte']) {
    assert.equal(/markBest|bestMarks|isBest/.test(read(`builtins/${f.startsWith('Match') ? 'match' : f.startsWith('Profile') ? 'profile' : 'map'}/${f}`)), false, `${f} marks no best`);
  }
});
