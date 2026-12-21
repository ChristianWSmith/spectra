// Tests for lib/keepalive.js — the Replay mini-player dock's pure
// navigation state: the keep-alive scope transition (which routes keep
// the mounted Replay instance alive, which freeze the captured hash,
// which destroy it), the resume rule (never resume a user's pause) and
// the ?back= origin capture.
// Run: node --test src/lib/keepalive.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import {
  nextReplayAlive,
  nextDocked,
  nextMiniStep,
  miniSizePx,
  MINI_STEPS,
  shouldResumeOnReturn,
  backOrigin,
} from './keepalive.js';

// Route shapes exactly as parseHash produces them (router.js).
const replay = (id) => ({ name: 'replay', id });
const match = (id, tab) => ({ name: 'match', id, ...(tab ? { tab } : {}) });

test('a replay route creates the instance, and refreshes its captured hash', () => {
  // First entry: nothing alive → record created with the raw hash.
  const first = nextReplayAlive(null, replay(5), '#/replay/5?back=match/5/rounds');
  assert.deepEqual(first, { id: 5, hash: '#/replay/5?back=match/5/rounds' });

  // Every later replay-route navigation (filter change, ?follow= release,
  // a same-id jump) REFRESHES the hash so the expand path always
  // carries the latest state — but the id stays the same key, so
  // App's {#key id} never remounts the component.
  const refreshed = nextReplayAlive(first, replay(5), '#/replay/5?cat=chat&back=match/5/economy');
  assert.deepEqual(refreshed, { id: 5, hash: '#/replay/5?cat=chat&back=match/5/economy' });

  // A DIFFERENT id replaces the record (App keys on id → old instance
  // destroyed, fresh load for the new match).
  const other = nextReplayAlive(first, replay(7), '#/replay/7');
  assert.deepEqual(other, { id: 7, hash: '#/replay/7' });
});

test('same-id match routes keep the instance and FREEZE the captured hash', () => {
  const prev = { id: 5, hash: '#/replay/5?cat=kill&back=match/5/rounds' };

  // Overview and every tab route keep the SAME
  // record — object identity included (the hash must not be re-captured
  // from a match hash, or the expand path would lose the replay query).
  assert.equal(nextReplayAlive(prev, match(5), '#/match/5'), prev);
  assert.equal(nextReplayAlive(prev, match(5, 'Economy'), '#/match/5/economy'), prev);
  assert.equal(nextReplayAlive(prev, match(5, 'Rounds'), '#/match/5/rounds'), prev);
});

test('any other route KEEPS the instance (hash frozen); only no-route / cold start holds nothing', () => {
  const prev = { id: 5, hash: '#/replay/5' };

  // Another match id, even a match route: the record survives, untouched.
  assert.equal(nextReplayAlive(prev, match(6), '#/match/6'), prev);
  assert.equal(nextReplayAlive(prev, match(6, 'Rounds'), '#/match/6/rounds?round=1'), prev);
  // Top-level tabs and friends: the dock/hidden instance follows the user.
  assert.equal(nextReplayAlive(prev, { name: 'library' }, '#/library'), prev);
  assert.equal(nextReplayAlive(prev, { name: 'settings' }, '#/settings'), prev);
  assert.equal(nextReplayAlive(prev, { name: 'player', steamId: '76561198012345678' }, '#/player/76561198012345678'), prev);

  // Cold start on a non-replay route: nothing alive, nothing created.
  assert.equal(nextReplayAlive(null, match(5), '#/match/5'), null);
  assert.equal(nextReplayAlive(null, { name: 'library' }, '#/library'), null);
  // Defensive: no route at all → no instance.
  assert.equal(nextReplayAlive({ id: 5, hash: 'x' }, undefined, ''), null);
});

test('nextDocked: minimize docks, any replay route expands (clears), other routes keep the state', () => {
  // Minimize (App sets it true, then the nav lands on the origin route).
  assert.equal(nextDocked(true, match(5), undefined), true);
  assert.equal(nextDocked(true, { name: 'library' }, undefined), true);
  // A top-level tab straight from the expanded replay: hidden, not docked.
  assert.equal(nextDocked(false, { name: 'library' }, undefined), false);
  assert.equal(nextDocked(false, match(5), undefined), false);
  // The dock follows the user across views until it is expanded again.
  assert.equal(nextDocked(true, { name: 'settings' }, undefined), true);
  // Expanding (arriving on the replay route) always clears the dock.
  assert.equal(nextDocked(true, replay(5), undefined), false);
  assert.equal(nextDocked(true, null, undefined), false);
});

test('mini size: 3 steps (min, midpoint, max) from 320x220 to 640x440, clamped', () => {
  assert.equal(MINI_STEPS, 2);
  assert.equal(nextMiniStep(0, -1), 0); // the minimum stays the minimum
  assert.equal(nextMiniStep(0, 1), 1);
  assert.equal(nextMiniStep(1, 1), 2);
  assert.equal(nextMiniStep(MINI_STEPS, 1), MINI_STEPS); // the maximum stays the maximum
  assert.equal(nextMiniStep(2, -1), 1);
  assert.equal(nextMiniStep(undefined, 1), 1);
  assert.deepEqual(miniSizePx(0), { w: 320, h: 220 });
  assert.deepEqual(miniSizePx(1), { w: 480, h: 330 });
  assert.deepEqual(miniSizePx(MINI_STEPS), { w: 640, h: 440 });
  assert.deepEqual(miniSizePx(99), { w: 640, h: 440 });
});

test('the resume rule: an in-flight load or a playing engine resumes; a deliberate pause does not', () => {
  // Load still in progress (no engine): a fresh entry autoplays, so
  // returning must play — both orders (load finishing before vs. after
  // the return) are covered by this flag plus startEngine's active gate.
  assert.equal(shouldResumeOnReturn(false, false), true);
  assert.equal(shouldResumeOnReturn(false, true), true);
  // Engine live and playing when the user left → keeps playing while
  // docked (no pause on leave); return resumes (a no-op while playing).
  assert.equal(shouldResumeOnReturn(true, true), true);
  // Engine live and PAUSED → the user's deliberate pause, never resumed.
  assert.equal(shouldResumeOnReturn(true, false), false);
});

test('backOrigin: the current hash as a ?back= value (no #, no leading /)', () => {
  assert.equal(backOrigin('#/match/5/economy'), 'match/5/economy');
  assert.equal(backOrigin('#/match/5'), 'match/5');
  assert.equal(backOrigin('#/match/5/round/3?back=match/5/rounds'), 'match/5/round/3?back=match/5/rounds');
  assert.equal(backOrigin('#match/5'), 'match/5'); // tolerated, no slash
  assert.equal(backOrigin(''), '');
  assert.equal(backOrigin(undefined), '');
});
