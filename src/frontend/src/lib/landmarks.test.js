// Tests for the landmark world vocabulary (lib/replay/landmarks.js): the
// weapon → detonation visual decision and the Molotov ≡ Incendiary match
// the renderer and the sfx cues read. Run: node --test
// src/lib/landmarks.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import {
  detonationStyle,
  detonationStyleOf,
  sameUtilityWeapon,
} from './replay/landmarks.js';

test('detonationStyle / detonationStyleOf: the one weapon → visual decision', () => {
  assert.equal(detonationStyle('Smoke Grenade'), 'smoke');
  assert.equal(detonationStyle('Molotov'), 'fire');
  assert.equal(detonationStyle('Incendiary Grenade'), 'fire');
  // WHY 'he' (rewritten deliberately — this used to be 'decoy'): the
  // exploding decoy plays BaseGrenade.Explode = the HE files (spec
  // research 2026-11-07, verified 5/5 demos; CS2.md "Sound assets"
  // records the decoy has no detonation sound of its own), so one
  // animation + one sound covers both — the renderer's HE ring and
  // sfx.js's 'Decoy Grenade' → 'HE Grenade' cue remap both read this.
  assert.equal(detonationStyle('Decoy Grenade'), 'he');
  assert.equal(detonationStyle('Flashbang'), 'flash');
  assert.equal(detonationStyle('HE Grenade'), 'he');
  // Unknown / absent weapon — the generic ring, never a guess:
  assert.equal(detonationStyle('AK-47'), 'detonation');
  assert.equal(detonationStyle(''), 'detonation');
  assert.equal(detonationStyle(undefined), 'detonation');
  // detonationStyleOf prefers the row's PRE-COMPUTED bucket (it already
  // went through detonationStyle) and falls back to the weapon for a
  // generic bucket / a defensive kind spelling with no weapon.
  assert.equal(detonationStyleOf({ bucket: 'smoke', weapon: '' }), 'smoke');
  assert.equal(detonationStyleOf({ bucket: 'detonation', weapon: 'Flashbang' }), 'flash');
  assert.equal(detonationStyleOf({ bucket: 'detonation', weapon: undefined }), 'detonation');
  assert.equal(detonationStyleOf({ bucket: '', weapon: 'Molotov' }), 'fire');
  assert.equal(detonationStyleOf(null), 'detonation');
});

test('sameUtilityWeapon: exact match, Molotov ≡ Incendiary, absent never blocks', () => {
  assert.equal(sameUtilityWeapon('Smoke Grenade', 'Smoke Grenade'), true);
  assert.equal(sameUtilityWeapon('HE Grenade', 'Flashbang'), false);
  // The pairing rule: the throw records "Molotov" while the burn
  // detonation records "Incendiary Grenade" (models/weapons.go) — the
  // molotov flight must still pair.
  assert.equal(sameUtilityWeapon('Molotov', 'Incendiary Grenade'), true);
  assert.equal(sameUtilityWeapon('Incendiary Grenade', 'Molotov'), true);
  assert.equal(sameUtilityWeapon('Molotov', 'Smoke Grenade'), false);
  // Unknown on either side never vetoes a pair (the pairing's own rule).
  assert.equal(sameUtilityWeapon('', 'HE Grenade'), true);
  assert.equal(sameUtilityWeapon('HE Grenade', undefined), true);
});
