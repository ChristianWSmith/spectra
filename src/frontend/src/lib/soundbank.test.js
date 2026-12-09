// Session sound bank tests (lib/replay/soundbank.js): concurrent requests
// share one decode, warm-up is idempotent and re-runnable (a new manifest URL
// is picked up), an empty manifest is a no-op, and a replay opening mid-warm
// goes urgent: its URLs jump the queue and the limit rises to the old pool
// size. Everything is injected (manifest, fetch, decode context, yields), so
// the bank runs without a DOM or a real AudioContext.
// Run: node --test src/lib/soundbank.test.js (from frontend/).
import test from 'node:test';
import assert from 'node:assert/strict';

const { createSoundBank, WARM_CONCURRENCY, URGENT_CONCURRENCY } = await import(
  './replay/soundbank.js'
);

const flush = () => new Promise((r) => setTimeout(r, 0));

// A fake bank wired to a mutable manifest. Every fetch is recorded; each
// decode returns a buffer tagged with its URL. `gated` holds the fetches
// until the test opens them (so the test controls the schedule).
function fakeBank({ manifest, gated = false, idleConcurrency, urgentConcurrency } = {}) {
  const state = { manifest, fetched: [], decodes: 0, inFlight: 0, maxInFlight: 0, gates: new Map() };
  const bank = createSoundBank({
    loadManifest: async () => state.manifest,
    fetchFn: async (url) => {
      state.fetched.push(url);
      state.inFlight++;
      state.maxInFlight = Math.max(state.maxInFlight, state.inFlight);
      if (gated) await new Promise((r) => state.gates.set(url, r));
      state.inFlight--;
      return { ok: true, arrayBuffer: async () => ({ url }) };
    },
    makeDecodeContext: () => ({
      decodeAudioData: async (raw) => {
        state.decodes++;
        return { url: raw.url };
      },
    }),
    yieldFn: async () => {},
    idleConcurrency,
    urgentConcurrency,
    canDecode: () => true,
  });
  return { bank, state };
}

// openAll — open each gated fetch as it appears until `count` have been
// fetched and none is still held.
async function openAll(state, count) {
  while (state.fetched.length < count || state.gates.size > 0) {
    for (const [url, open] of [...state.gates]) {
      state.gates.delete(url);
      open();
    }
    await flush();
  }
}

const manifestOf = (...urls) => ({ sounds: { group: urls } });

test('bank: concurrent requests for one URL share ONE decode', async () => {
  const { bank, state } = fakeBank({ manifest: manifestOf() });
  const [a, b, c] = await Promise.all([
    bank.whenDecoded('/api/sounds/x.wav'),
    bank.whenDecoded('/api/sounds/x.wav'),
    bank.whenDecoded('/api/sounds/x.wav'),
  ]);
  assert.equal(state.fetched.length, 1, 'one fetch');
  assert.equal(state.decodes, 1, 'one decode');
  assert.equal(a, b);
  assert.equal(b, c);
  assert.equal(bank.getBuffer('/api/sounds/x.wav'), a, 'the buffer is cached');
  // A later request is a cache hit: no new fetch, no new decode.
  await bank.whenDecoded('/api/sounds/x.wav');
  assert.equal(state.fetched.length, 1);
  assert.equal(state.decodes, 1);
});

test('bank: a failed fetch rejects, is not cached, and a later request retries', async () => {
  let fail = true;
  const bank = createSoundBank({
    loadManifest: async () => manifestOf(),
    fetchFn: async (url) => (fail ? { ok: false, status: 404 } : { ok: true, arrayBuffer: async () => ({ url }) }),
    makeDecodeContext: () => ({ decodeAudioData: async (raw) => ({ url: raw.url }) }),
    yieldFn: async () => {},
  });
  await assert.rejects(bank.whenDecoded('/api/sounds/gone.wav'), /HTTP 404/);
  assert.equal(bank.getBuffer('/api/sounds/gone.wav'), null);
  fail = false;
  const buf = await bank.whenDecoded('/api/sounds/gone.wav');
  assert.equal(buf.url, '/api/sounds/gone.wav');
});

test('bank: warmSounds decodes the manifest once; a second warm is a no-op', async () => {
  const { bank, state } = fakeBank({ manifest: manifestOf('/api/sounds/a.wav', '/api/sounds/b.wav') });
  await bank.warm();
  assert.equal(state.decodes, 2);
  assert.equal(bank.progress().ready, 2);
  await bank.warm();
  assert.equal(state.fetched.length, 2, 'idempotent: no refetch');
  assert.equal(state.decodes, 2, 'idempotent: no new decode');
});

test('bank: a URL listed by two groups is decoded once', async () => {
  const { bank, state } = fakeBank({
    manifest: { sounds: { a: ['/api/sounds/shared.wav'], b: ['/api/sounds/shared.wav'] } },
  });
  await bank.warm();
  assert.equal(state.decodes, 1);
});

test('bank: re-warm after a manifest change picks up the new URLs only', async () => {
  const { bank, state } = fakeBank({ manifest: manifestOf('/api/sounds/a.wav') });
  await bank.warm();
  assert.equal(state.decodes, 1);
  state.manifest = manifestOf('/api/sounds/a.wav', '/api/sounds/new.wav');
  await bank.warm();
  assert.equal(state.decodes, 2, 'only the new URL is decoded');
  assert.ok(bank.getBuffer('/api/sounds/new.wav'));
  assert.equal(state.fetched.filter((u) => u === '/api/sounds/a.wav').length, 1);
});

test('bank: an empty or missing manifest is a no-op', async () => {
  for (const manifest of [{ extracted: false, count: 0, sounds: {} }, null]) {
    const { bank, state } = fakeBank({ manifest });
    await bank.warm();
    assert.equal(state.fetched.length, 0);
    assert.equal(bank.progress().ready, 0);
    assert.equal(bank.progress().warming, false);
  }
});

test('bank: reset drops every buffer, so the next warm decodes again', async () => {
  const { bank, state } = fakeBank({ manifest: manifestOf('/api/sounds/a.wav') });
  await bank.warm();
  bank.reset();
  assert.equal(bank.getBuffer('/api/sounds/a.wav'), null);
  await bank.warm();
  assert.equal(state.decodes, 2);
});

test('bank: warm runs two at a time while idle', async () => {
  const urls = Array.from({ length: 8 }, (_, i) => `/api/sounds/f${i}.wav`);
  const { bank, state } = fakeBank({ manifest: manifestOf(...urls), gated: true });
  const done = bank.warm();
  await flush();
  assert.equal(state.inFlight, WARM_CONCURRENCY);
  await openAll(state, urls.length);
  await done;
  assert.equal(state.maxInFlight, WARM_CONCURRENCY);
  assert.equal(state.decodes, urls.length);
});

test('bank: a replay opening mid-warm goes urgent, reorders the queue and lifts the limit', async () => {
  const urls = Array.from({ length: 12 }, (_, i) => `/api/sounds/u${i}.wav`);
  const { bank, state } = fakeBank({ manifest: manifestOf(...urls), gated: true });
  const done = bank.warm();
  await flush();
  assert.equal(state.fetched.length, WARM_CONCURRENCY, 'idle: two started');
  // The replay opens: its URLs (the last two) jump the queue.
  const release = bank.beginUrgent(['/api/sounds/u11.wav', '/api/sounds/u10.wav']);
  assert.equal(bank.progress().limit, URGENT_CONCURRENCY);
  await flush();
  // Open gates until everything settles.
  await openAll(state, urls.length);
  await done;
  assert.deepEqual(
    state.fetched.slice(0, 4),
    ['/api/sounds/u0.wav', '/api/sounds/u1.wav', '/api/sounds/u11.wav', '/api/sounds/u10.wav'],
    'the replay URLs started first, in their given order',
  );
  assert.equal(state.maxInFlight, URGENT_CONCURRENCY, 'urgent mode ran six at a time');
  release();
  assert.equal(bank.progress().limit, WARM_CONCURRENCY, 'no replay active: back to idle');
  assert.equal(bank.progress().urgent, 0);
});

test('bank: cues nearest the playhead are decoded first', async () => {
  const urls = Array.from({ length: 6 }, (_, i) => `/api/sounds/q${i}.wav`);
  const { bank, state } = fakeBank({ manifest: manifestOf(...urls), gated: true });
  const done = bank.warm();
  await flush();
  // The engine's cue-order (sfx.js cueGroupOrder: q5 and q3 are near the
  // playhead, q4 is far) is handed to the bank as a URL list.
  bank.prioritize(['/api/sounds/q5.wav', '/api/sounds/q3.wav', '/api/sounds/q4.wav']);
  await openAll(state, urls.length);
  await done;
  assert.deepEqual(
    state.fetched.slice(2, 5),
    ['/api/sounds/q5.wav', '/api/sounds/q3.wav', '/api/sounds/q4.wav'],
  );
});

// ensureDecoded: the replay load gate. It must resolve at once when nothing is
// missing, wait for the decodes it needs, never reject, and release its urgency.
const settle = (p) => {
  const out = { done: false };
  p.then(() => (out.done = true));
  return out;
};

test('ensureDecoded: resolves at once and fetches nothing when every URL is cached', async () => {
  const urls = ['/a.wav', '/b.wav'];
  const { bank, state } = fakeBank({ manifest: manifestOf(...urls) });
  await Promise.all(urls.map((u) => bank.whenDecoded(u)));
  const before = state.fetched.length;
  const p = bank.ensureDecoded(urls, { timeoutMs: 1000 });
  const out = settle(p);
  await flush();
  assert.equal(out.done, true, 'settled without waiting for a timer');
  assert.equal(state.fetched.length, before, 'no fetch for cached URLs');
  assert.equal(bank.progress().urgent, 0, 'no urgency taken when nothing is missing');
});

test('ensureDecoded: waits for the in-flight and queued decodes, then resolves with every buffer cached', async () => {
  const urls = ['/a.wav', '/b.wav', '/c.wav'];
  const { bank, state } = fakeBank({ manifest: manifestOf(...urls), gated: true });
  const first = bank.whenDecoded('/a.wav'); // already in flight, held by the gate
  const p = bank.ensureDecoded(urls, { timeoutMs: 5000 });
  const out = settle(p);
  await flush();
  assert.equal(out.done, false, 'still waiting while decodes are held');
  await openAll(state, 3);
  await p;
  await first;
  for (const u of urls) assert.ok(bank.getBuffer(u), `${u} is decoded`);
  assert.equal(state.decodes, 3, 'one decode per URL');
});

test('ensureDecoded: resolves at the timeout without rejecting, and the rest keeps decoding', async () => {
  const { bank, state } = fakeBank({ manifest: manifestOf('/slow.wav'), gated: true });
  const t0 = Date.now();
  await bank.ensureDecoded(['/slow.wav'], { timeoutMs: 20 });
  assert.ok(Date.now() - t0 < 2000, 'resolved at the deadline, not when the decode finishes');
  assert.equal(bank.getBuffer('/slow.wav'), null, 'the decode is still outstanding');
  assert.equal(bank.progress().urgent, 0, 'urgency released at the timeout');
  // The decode is not cancelled: it lands in the bank when its fetch opens.
  await openAll(state, 1);
  assert.ok(bank.getBuffer('/slow.wav'), 'the background decode still lands');
});

test('ensureDecoded: a failed decode counts as settled and never rejects', async () => {
  const bank = createSoundBank({
    loadManifest: async () => manifestOf(),
    fetchFn: async (url) => ({ ok: url !== '/bad.wav', status: 404, arrayBuffer: async () => ({ url }) }),
    makeDecodeContext: () => ({ decodeAudioData: async (raw) => ({ url: raw.url }) }),
    yieldFn: async () => {},
    canDecode: () => true,
  });
  await bank.whenDecoded('/good.wav');
  await assert.doesNotReject(bank.ensureDecoded(['/good.wav', '/bad.wav'], { timeoutMs: 5000 }));
  assert.equal(bank.getBuffer('/bad.wav'), null, 'a failure is not cached');
  assert.equal(bank.progress().failed, 1);
  assert.equal(bank.progress().urgent, 0, 'urgency released after a failure');
});

test('ensureDecoded: releases its urgency once it settles, so the limit drops back to idle', async () => {
  const { bank, state } = fakeBank({ manifest: manifestOf('/a.wav', '/b.wav'), gated: true });
  const p = bank.ensureDecoded(['/a.wav', '/b.wav'], { timeoutMs: 5000 });
  await flush();
  assert.equal(bank.progress().urgent, 1, 'urgent while the gate waits');
  assert.equal(bank.progress().limit, URGENT_CONCURRENCY);
  await openAll(state, 2);
  await p;
  assert.equal(bank.progress().urgent, 0);
  assert.equal(bank.progress().limit, WARM_CONCURRENCY);
});

test('ensureDecoded: without an audio decoder it resolves at once and fetches nothing', async () => {
  const fetched = [];
  const bare = createSoundBank({
    loadManifest: async () => manifestOf('/a.wav'),
    fetchFn: async (url) => {
      fetched.push(url);
      return { ok: true, arrayBuffer: async () => ({}) };
    },
    canDecode: () => false,
  });
  await bare.ensureDecoded(['/a.wav'], { timeoutMs: 5000 });
  assert.equal(fetched.length, 0, 'no fetch when audio cannot decode');
  assert.equal(bare.progress().urgent, 0);
});
