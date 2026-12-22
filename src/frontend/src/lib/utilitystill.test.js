// Pure checks for the Render tab's still (utilitystill.js): the pin row's values map to the route's
// query, crouched defaults to standing, the pitch sign is kept as stored, and the crouch lookup reads
// the grenade_throw detail_json "crouch" key.
import test from 'node:test';
import assert from 'node:assert/strict';
import { stillQuery, stillUrl, throwLookupSql, crouchedOf } from './utilitystill.js';

const pin = { map: 'de_mirage', pos: [1.5, -2, 3], ang: [-10, 90], matchId: 7, throwTick: 500, thrower: '7656', kind: 'flash' };

test('the pin values map to x, y, z, yaw and pitch in that order', () => {
  assert.equal(stillQuery(pin), 'x=1.5&y=-2&z=3&yaw=90&pitch=-10');
});

test('pitch keeps the stored sign (positive looks down)', () => {
  assert.equal(new URLSearchParams(stillQuery({ pos: [0, 0, 0], ang: [25, 0] })).get('pitch'), '25');
  assert.equal(new URLSearchParams(stillQuery({ pos: [0, 0, 0], ang: [-25, 0] })).get('pitch'), '-25');
});

test('crouched is omitted by default (standing) and sent as 1 when asked', () => {
  assert.equal(stillQuery(pin).includes('crouched'), false);
  assert.equal(stillQuery(pin, { crouched: false }).includes('crouched'), false);
  assert.equal(stillQuery(pin, { crouched: true }).endsWith('&crouched=1'), true);
});

test('the route path carries the map as its segment', () => {
  assert.equal(stillUrl(pin), '/api/utility-still/de_mirage?x=1.5&y=-2&z=3&yaw=90&pitch=-10');
});

test('the lookup selects the throw row by match, tick, thrower and the kind weapon', () => {
  const sql = throwLookupSql({ ...pin, thrower: "7'6" });
  assert.match(sql, /FROM events WHERE match_id = 7 AND kind = 'grenade_throw' AND tick = 500/);
  assert.match(sql, /attacker = '7''6'/);
  assert.match(sql, /weapon IN \('Flashbang'\)/);
  assert.match(throwLookupSql({ ...pin, kind: 'molotov' }), /weapon IN \('Molotov', 'Incendiary Grenade'\)/);
});

test('crouched is read from the row detail: true only when the throw was ducked', () => {
  assert.equal(crouchedOf({ rows: [['{"crouch":true,"pos":[0,0,0],"ang":[0,0]}']] }), true);
  assert.equal(crouchedOf({ rows: [['{"crouch":false}']] }), false);
  assert.equal(crouchedOf({ rows: [['{"pos":[0,0,0]}']] }), false);
  assert.equal(crouchedOf({ rows: [] }), false);
  assert.equal(crouchedOf(null), false);
});
