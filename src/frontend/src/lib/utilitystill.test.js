// Checks for the Render tab's still (utilitystill.js): the pin row's values map to the route's query,
// crouched defaults to standing, the pitch sign is kept as stored, the crouch lookup reads the
// grenade_throw detail_json "crouch" key, and the fetch keeps its object URL only for a live answer.
import test from 'node:test';
import assert from 'node:assert/strict';
import { stillQuery, stillUrl, throwLookupSql, crouchedOf, fetchUtilityStill } from './utilitystill.js';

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

// fetchUtilityStill: fetch and the object-URL factory are stubbed per test and restored after.
async function withStubs(fetchImpl, fn) {
  const realFetch = globalThis.fetch;
  const realCreate = URL.createObjectURL;
  const created = [];
  globalThis.fetch = fetchImpl;
  URL.createObjectURL = (b) => {
    created.push(b);
    return `blob:test/${created.length}`;
  };
  try {
    return await fn(created);
  } finally {
    globalThis.fetch = realFetch;
    URL.createObjectURL = realCreate;
  }
}
const pngBlob = () => new Blob([new Uint8Array([137, 80, 78, 71])], { type: 'image/png' });
const okAnswer = (textured) => ({
  ok: true,
  status: 200,
  headers: new Headers(textured === undefined ? {} : { 'X-Utility-Still-Textured': textured }),
  blob: async () => pngBlob(),
});
const abortError = () => Object.assign(new Error('aborted'), { name: 'AbortError' });

test('a live answer returns an object URL, the same PNG bytes, and textured by default', async () => {
  await withStubs(async () => okAnswer(), async (created) => {
    const r = await fetchUtilityStill(pin, new AbortController().signal);
    assert.equal(r.url, 'blob:test/1');
    assert.equal(r.blob, created[0]);
    assert.equal(r.textured, true);
  });
});

test('the untextured header marks the still as the fallback, any other value as textured', async () => {
  await withStubs(async () => okAnswer('false'), async () => {
    assert.equal((await fetchUtilityStill(pin, new AbortController().signal)).textured, false);
  });
  await withStubs(async () => okAnswer('true'), async () => {
    assert.equal((await fetchUtilityStill(pin, new AbortController().signal)).textured, true);
  });
});

test('the request is the route for the pin, crouched only when asked, and carries the signal', async () => {
  const ac = new AbortController();
  const seen = [];
  await withStubs(async (url, init) => {
    seen.push({ url, signal: init.signal });
    return okAnswer();
  }, async () => {
    await fetchUtilityStill(pin, ac.signal, { crouched: true });
  });
  assert.equal(seen[0].url, stillUrl(pin, { crouched: true }));
  assert.equal(seen[0].signal, ac.signal);
});

test('a non-OK status throws and creates no object URL', async () => {
  await withStubs(async () => ({ ok: false, status: 404, headers: new Headers() }), async (created) => {
    await assert.rejects(fetchUtilityStill(pin, new AbortController().signal), /HTTP 404/);
    assert.equal(created.length, 0);
  });
});

test('an abort during the body read throws AbortError and never creates an object URL', async () => {
  const ac = new AbortController();
  await withStubs(async () => ({
    ok: true,
    status: 200,
    headers: new Headers(),
    blob: async () => {
      ac.abort(); // the pin was superseded while the body was read
      return pngBlob();
    },
  }), async (created) => {
    await assert.rejects(fetchUtilityStill(pin, ac.signal), { name: 'AbortError' });
    assert.equal(created.length, 0);
  });
});

test('an abort rejected by fetch propagates as the same AbortError, with no object URL', async () => {
  await withStubs(async () => Promise.reject(abortError()), async (created) => {
    await assert.rejects(fetchUtilityStill(pin, new AbortController().signal), { name: 'AbortError' });
    assert.equal(created.length, 0);
  });
});
