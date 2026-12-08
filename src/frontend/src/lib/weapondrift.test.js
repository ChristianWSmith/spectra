// The drift pin between Go's weapon tables and the replay/match tables that
// repeat them (AGENTS.md: a gun or grenade added on one side only is a silent
// gap). The Go side is read from internal/models/weapons.go, so a new firearm
// in WeaponDataKeys, the primary/secondary sets or utilityWeaponKinds fails
// here until every JS table that should carry it does.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { GUN_WEAPONS } from './replay/bullets.js';
import { PRIMARY_WEAPONS, SECONDARY_WEAPONS } from './replay/loadout.js';
import { groupWeapons, GRENADE_ORDER } from './weapontypes.js';

const GO_SRC = readFileSync(fileURLToPath(new URL('../../../internal/models/weapons.go', import.meta.url)), 'utf8');

// goTableKeys returns the quoted keys of one Go map literal, `var <name> = ...{`
// through its closing brace at the start of a line.
function goTableKeys(name) {
  const start = GO_SRC.indexOf(`var ${name} = map[`);
  assert.ok(start >= 0, `models/weapons.go declares ${name}`);
  const end = GO_SRC.indexOf('\n}', start);
  const body = GO_SRC.slice(start, end);
  return [...body.matchAll(/"([^"]+)":/g)].map((m) => m[1]);
}

// The primary and secondary sets are declared as lists of "Name": {} pairs
// (map[string]struct{}), so the same scan reads them.
const GO_WEAPON_DATA_KEYS = goTableKeys('WeaponDataKeys');
const GO_PRIMARY = goTableKeys('primaryWeapons');
const GO_SECONDARY = goTableKeys('secondaryWeapons');
const GO_UTILITY = goTableKeys('utilityWeaponKinds');

test('the Go firearm table is read', () => {
  assert.ok(GO_WEAPON_DATA_KEYS.length > 20, `read ${GO_WEAPON_DATA_KEYS.length} firearms`);
  assert.ok(GO_PRIMARY.length > 10 && GO_SECONDARY.length > 5);
});

test('every firearm Go knows is a gun for the replay (GUN_WEAPONS)', () => {
  for (const name of GO_WEAPON_DATA_KEYS) {
    assert.ok(GUN_WEAPONS.has(name), `${name} is in models.WeaponDataKeys but not in replay/bullets.js GUN_WEAPONS`);
  }
});

test('the Go primary and secondary sets match the loadout tables', () => {
  for (const name of GO_PRIMARY) {
    assert.ok(PRIMARY_WEAPONS.has(name), `${name} is in models primaryWeapons but not in loadout.js PRIMARY_WEAPONS`);
  }
  for (const name of PRIMARY_WEAPONS) {
    assert.ok(GO_PRIMARY.includes(name), `${name} is in loadout.js PRIMARY_WEAPONS but not in models primaryWeapons`);
  }
  for (const name of GO_SECONDARY) {
    assert.ok(SECONDARY_WEAPONS.has(name), `${name} is in models secondaryWeapons but not in loadout.js SECONDARY_WEAPONS`);
  }
  for (const name of SECONDARY_WEAPONS) {
    assert.ok(GO_SECONDARY.includes(name), `${name} is in loadout.js SECONDARY_WEAPONS but not in models secondaryWeapons`);
  }
});

test('every firearm Go knows has a weapon type (not "other")', () => {
  for (const name of GO_WEAPON_DATA_KEYS) {
    const [group] = groupWeapons([name], () => 0);
    assert.ok(group && group.type !== 'other', `${name} is in models.WeaponDataKeys but groups as "other" in weapontypes.js`);
  }
});

test('the Go utility grenades are the JS grenades, both ways', () => {
  assert.deepEqual([...GO_UTILITY].sort(), [...GRENADE_ORDER].sort());
});
