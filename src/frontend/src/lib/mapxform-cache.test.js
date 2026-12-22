// Pack cache (components/mapxform.js): loadCachedMapPack reuses one parsed pack
// per map, drops a null or rejected load so the next call retries, and an
// invalidation refetches. Run: node --test src/lib/mapxform-cache.test.js (from frontend/)

import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  loadCachedMapPack,
  invalidateCachedMapPacks,
  loadRadarImage,
  invalidateRadarImages,
} from './components/mapxform.js';

const realFetch = globalThis.fetch;

// A stub that counts meta.json reads per URL. `plan` maps a URL to a
// response factory; unknown URLs answer 404.
function stubFetch(plan) {
  const calls = [];
  globalThis.fetch = async (url) => {
    calls.push(String(url));
    const make = plan[String(url)];
    if (!make) return { ok: false, status: 404, json: async () => ({}) };
    return make();
  };
  return calls;
}

const okMeta = (scale) => () => ({
  ok: true,
  status: 200,
  json: async () => ({ transform: { pos_x: 0, pos_y: 0, scale }, radar: { width: 512, height: 512 } }),
});

test('two loads of one map fetch meta.json once', async () => {
  invalidateCachedMapPacks();
  const calls = stubFetch({ '/api/mappack/de_a/meta.json': okMeta(4) });
  try {
    const a = await loadCachedMapPack('de_a');
    const b = await loadCachedMapPack('de_a');
    assert.equal(a, b, 'the same settled pack object is returned');
    assert.equal(a.transform.scale, 4);
    assert.deepEqual(calls, ['/api/mappack/de_a/meta.json']);
  } finally {
    globalThis.fetch = realFetch;
    invalidateCachedMapPacks();
  }
});

test('a failed load is not cached: the next call retries', async () => {
  invalidateCachedMapPacks();
  let fail = true;
  const calls = [];
  globalThis.fetch = async (url) => {
    calls.push(String(url));
    if (fail) throw new Error('network down');
    return okMeta(2)();
  };
  try {
    const first = await loadCachedMapPack('de_b');
    assert.equal(first, null, 'a rejected read resolves to null (loadMapPack contract)');
    fail = false;
    const second = await loadCachedMapPack('de_b');
    assert.ok(second && second.transform, 'the retry reads the pack');
    assert.equal(calls.filter((u) => u.endsWith('/api/mappack/de_b/meta.json')).length, 2);
  } finally {
    globalThis.fetch = realFetch;
    invalidateCachedMapPacks();
  }
});

test('a map with no pack (null) is not cached either', async () => {
  invalidateCachedMapPacks();
  const calls = stubFetch({});
  try {
    assert.equal(await loadCachedMapPack('de_none'), null);
    assert.equal(await loadCachedMapPack('de_none'), null);
    // Both sources (api, bundled) are asked on each attempt.
    assert.equal(calls.length, 4);
  } finally {
    globalThis.fetch = realFetch;
    invalidateCachedMapPacks();
  }
});

test('an invalidation refetches the map', async () => {
  invalidateCachedMapPacks();
  const calls = stubFetch({ '/api/mappack/de_c/meta.json': okMeta(8) });
  try {
    await loadCachedMapPack('de_c');
    invalidateCachedMapPacks();
    const again = await loadCachedMapPack('de_c');
    assert.equal(again.transform.scale, 8);
    assert.equal(calls.filter((u) => u.endsWith('de_c/meta.json')).length, 2);
  } finally {
    globalThis.fetch = realFetch;
    invalidateCachedMapPacks();
  }
});

test('two concurrent loads of one map share the single in-flight read', async () => {
  invalidateCachedMapPacks();
  const calls = stubFetch({ '/api/mappack/de_e/meta.json': okMeta(3) });
  try {
    const [a, b] = await Promise.all([loadCachedMapPack('de_e'), loadCachedMapPack('de_e')]);
    assert.equal(a, b);
    assert.deepEqual(calls, ['/api/mappack/de_e/meta.json']);
  } finally {
    globalThis.fetch = realFetch;
    invalidateCachedMapPacks();
  }
});

// Radar images: loadRadarImage decodes one Image per URL. The stub Image counts the
// decodes; a decode that rejects is the failure case.
const realImage = globalThis.Image;
function stubImage(outcomes) {
  const made = [];
  globalThis.Image = class {
    constructor() {
      this.src = '';
      made.push(this);
    }
    decode() {
      const next = outcomes.length ? outcomes.shift() : 'ok';
      return next === 'ok' ? Promise.resolve() : Promise.reject(new Error('decode failed'));
    }
  };
  return made;
}

test('a radar image is decoded once per URL, and the second call reuses it', async () => {
  invalidateRadarImages();
  const made = stubImage([]);
  try {
    const a = await loadRadarImage('/api/mappack/de_f/radar.png');
    const b = await loadRadarImage('/api/mappack/de_f/radar.png');
    assert.equal(a, b);
    assert.equal(made.length, 1);
    assert.equal(a.src, '/api/mappack/de_f/radar.png');
  } finally {
    globalThis.Image = realImage;
    invalidateRadarImages();
  }
});

test('a failed radar decode is not cached: the next call decodes again', async () => {
  invalidateRadarImages();
  const made = stubImage(['fail']);
  try {
    await assert.rejects(loadRadarImage('/maps/de_g/radar.png'), /decode failed/);
    const img = await loadRadarImage('/maps/de_g/radar.png');
    assert.ok(img);
    assert.equal(made.length, 2);
  } finally {
    globalThis.Image = realImage;
    invalidateRadarImages();
  }
});

test('invalidateRadarImages forces one re-decode of an unchanged URL', async () => {
  invalidateRadarImages();
  const made = stubImage([]);
  try {
    await loadRadarImage('/api/mappack/de_h/radar.png');
    invalidateRadarImages();
    await loadRadarImage('/api/mappack/de_h/radar.png');
    assert.equal(made.length, 2);
  } finally {
    globalThis.Image = realImage;
    invalidateRadarImages();
  }
});
