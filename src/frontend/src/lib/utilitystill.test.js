// Checks for the Render tab's still (utilitystill.js): the pin row's values map to the route's query
// with the recorded eye height, the pitch sign is kept as stored, a pin without an eye height has no
// query and no request, and the fetch keeps its object URL only for a live answer.
import test from 'node:test';
import assert from 'node:assert/strict';
import { pinEye, stillQuery, stillUrl, fetchUtilityStill } from './utilitystill.js';

const pin = { map: 'de_mirage', pos: [1.5, -2, 3], ang: [-10, 90], eyeZ: 46, matchId: 7, throwTick: 500, thrower: '7656', kind: 'flash' };

test('the pin values map to x, y, z, yaw, pitch and the eye height in that order', () => {
  assert.equal(stillQuery(pin), 'x=1.5&y=-2&z=3&yaw=90&pitch=-10&eye=46');
});

test('a pin without a usable eye height has no query and no route', () => {
  for (const eyeZ of [undefined, null, 0, -46, NaN, Infinity, '46']) {
    assert.equal(pinEye({ ...pin, eyeZ }), null, `eyeZ ${String(eyeZ)}`);
    assert.equal(stillQuery({ ...pin, eyeZ }), null, `eyeZ ${String(eyeZ)}`);
    assert.equal(stillUrl({ ...pin, eyeZ }), null, `eyeZ ${String(eyeZ)}`);
  }
});

test('different eye heights give different queries, so the still is keyed by the eye too', () => {
  assert.notEqual(stillQuery(pin), stillQuery({ ...pin, eyeZ: 64 }));
});

test('pitch keeps the stored sign (positive looks down)', () => {
  assert.equal(new URLSearchParams(stillQuery({ pos: [0, 0, 0], ang: [25, 0], eyeZ: 64 })).get('pitch'), '25');
  assert.equal(new URLSearchParams(stillQuery({ pos: [0, 0, 0], ang: [-25, 0], eyeZ: 64 })).get('pitch'), '-25');
});

test('the route path carries the map as its segment', () => {
  assert.equal(stillUrl(pin), '/api/utility-still/de_mirage?x=1.5&y=-2&z=3&yaw=90&pitch=-10&eye=46');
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

test('the request is the route for the pin and carries the signal', async () => {
  const ac = new AbortController();
  const seen = [];
  await withStubs(async (url, init) => {
    seen.push({ url, signal: init.signal });
    return okAnswer();
  }, async () => {
    await fetchUtilityStill(pin, ac.signal);
  });
  assert.equal(seen[0].url, stillUrl(pin));
  assert.equal(seen[0].signal, ac.signal);
});

test('a pin without an eye height is refused before any request', async () => {
  await withStubs(async () => {
    throw new Error('no request expected');
  }, async (created) => {
    await assert.rejects(fetchUtilityStill({ ...pin, eyeZ: undefined }, new AbortController().signal), /no eye height/);
    assert.equal(created.length, 0);
  });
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
