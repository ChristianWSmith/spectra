// throwfacts.test.js — the throw contract's reads: the chips a throw shows, the arrow for its
// direction, and the console command that reproduces it. Run: node --test src/lib/throwfacts.test.js
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parseThrow, throwChips, movementOf, dirGlyph, setposCommand, throwKey, utilKindOfWeapon } from './throwfacts.js';

test('setposCommand writes the exact position and view angle, six decimals each', () => {
  assert.equal(
    setposCommand([-1204.920776, -766.914917, 119.339912], [0, 112.000122]),
    'setpos_exact -1204.920776 -766.914917 119.339912;setang_exact 0.000000 112.000122 0.000000',
  );
  assert.equal(setposCommand([1, 2, 3], [-89.5, -0.25]), 'setpos_exact 1.000000 2.000000 3.000000;setang_exact -89.500000 -0.250000 0.000000');
});

test('setposCommand is null when the position or the angle is missing', () => {
  assert.equal(setposCommand(null, [0, 0]), null);
  assert.equal(setposCommand([1, 2, 3], null), null);
  assert.equal(setposCommand([1, 2], [0, 0]), null);
  assert.equal(setposCommand([1, NaN, 3], [0, 0]), null);
});

test('parseThrow reads the contract and leaves an absent or malformed key null', () => {
  const t = parseThrow('{"strength":"middle","crouch":true,"speed":200,"dir":"fl","pos":[1,2,3],"ang":[0,90]}');
  assert.deepEqual(t, { strength: 'middle', crouch: true, jump: null, speed: 200, dir: 'fl', pos: [1, 2, 3], ang: [0, 90] });
  assert.equal(parseThrow('{"strength":"lob","dir":"x","pos":[1,2]}').strength, null);
  assert.equal(parseThrow('not json'), null);
  assert.equal(parseThrow(''), null);
});

test('movementOf: 0 is still, up to 130 walking, above 130 running', () => {
  assert.equal(movementOf(0), 'still');
  assert.equal(movementOf(130), 'walking');
  assert.equal(movementOf(130.5), 'running');
  assert.equal(movementOf(null), null);
});

test('throwChips shows one chip per known aspect, the direction only when moving', () => {
  const still = throwChips({ strength: 'left', crouch: false, jump: false, speed: 0, dir: null });
  assert.deepEqual(still.map((c) => c.aspect), ['strength', 'stance', 'movement']);
  const running = throwChips({ strength: 'right', crouch: true, jump: true, speed: 240, dir: 'bl' });
  assert.deepEqual(running, [
    { aspect: 'strength', value: 'right' },
    { aspect: 'stance', value: 'crouching' },
    { aspect: 'jump', value: 'jumping' },
    { aspect: 'movement', value: 'running' },
    { aspect: 'direction', value: 'bl' },
  ]);
  assert.deepEqual(throwChips({}), []);
  assert.deepEqual(throwChips(null), []);
});

test('dirGlyph: cardinals use their arrow, diagonals a rotated up arrow', () => {
  assert.deepEqual(dirGlyph('f'), { icon: 'arrow-up', deg: 0, transform: null });
  assert.deepEqual(dirGlyph('b'), { icon: 'arrow-down', deg: 0, transform: null });
  assert.deepEqual(dirGlyph('l'), { icon: 'arrow-left', deg: 0, transform: null });
  assert.deepEqual(dirGlyph('r'), { icon: 'arrow-right', deg: 0, transform: null });
  assert.deepEqual(dirGlyph('fl'), { icon: 'arrow-up', deg: -45, transform: 'rotate(-45deg)' });
  assert.equal(dirGlyph('zz'), null);
});

test('the join key and the utility kind of a weapon agree with the extract side', () => {
  assert.equal(throwKey(120, '7656', 'smoke'), '120|7656|smoke');
  assert.equal(utilKindOfWeapon('Incendiary Grenade'), 'molotov');
  assert.equal(utilKindOfWeapon('Flashbang'), 'flash');
});

import { throwsByKey, kindMix } from './throwfacts.js';
test('throwsByKey keys each throw row, and the first row of a key wins', () => {
  const rows = [
    [100, 'steam', 'weapon_smokegrenade', '{"a":1}'],
    [100, 'steam', 'weapon_smokegrenade', '{"a":2}'],
  ];
  const key = throwKey(100, 'steam', utilKindOfWeapon('weapon_smokegrenade'));
  const m = throwsByKey(rows);
  assert.equal(m.size, 1);
  assert.deepEqual(m.get(key), parseThrow('{"a":1}'));
  assert.equal(throwsByKey(null).size, 0);
});
test('kindMix counts throws by kind in display order, leaving out no-kind rows', () => {
  assert.deepEqual(kindMix([{ kind: 'he' }, { kind: 'smoke' }, { kind: 'he' }, { kind: 'zzz' }, { kind: '' }]), [
    ['smoke', 1],
    ['he', 2],
    ['zzz', 1],
  ]);
});

test('throwKey: a match id keeps the same tick, thrower and kind in two matches apart', () => {
  assert.equal(throwKey(100, '7', 'flash'), '100|7|flash');
  assert.equal(throwKey(100, '7', 'flash', undefined), '100|7|flash');
  assert.notEqual(throwKey(100, '7', 'flash', 1), throwKey(100, '7', 'flash', 2));
  assert.equal(throwKey(100, '7', 'flash', 1), '1|100|7|flash');
});
