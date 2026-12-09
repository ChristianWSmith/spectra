// Tests for lib/replay/probereport.js — the probe's file sink on the
// frontend: the no-op contract (not armed / probe off → no fetch, no timer,
// no listener), the report's top-level shape, and the schedule (10 s, 30 s,
// the backend's exit, close, unload). Pure: an injected fetch, timers,
// window and clock; no DOM, no backend.
// Run: node --test src/lib/replay/probereport.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { createFrameProbe } from './frameprobe.js';
import {
  PROBE_KEEPALIVE_MAX_BYTES,
  buildProbeReport,
  sendProbeReport,
  startProbeReport,
} from './probereport.js';

// fakeEngine — just the onChange subscription the reporter uses.
function fakeEngine() {
  const subs = new Set();
  return {
    onChange(fn) {
      subs.add(fn);
      return () => subs.delete(fn);
    },
    emit(st) {
      for (const fn of subs) fn(st);
    },
    subs,
  };
}

// fakeEnv — timers keyed by ms, a fetch recorder, a window stub.
function fakeEnv({ config = { exitAfterSec: 0 } } = {}) {
  const timers = [];
  const posts = [];
  const listeners = new Map();
  const fetchImpl = (url, init) => {
    if (init && init.method === 'POST') {
      posts.push({ url, body: JSON.parse(init.body) });
      return Promise.resolve({ ok: true });
    }
    return Promise.resolve({ ok: true, json: () => Promise.resolve(config) });
  };
  const win = {
    addEventListener: (ev, fn) => listeners.set(ev, fn),
    removeEventListener: (ev) => listeners.delete(ev),
  };
  return {
    timers,
    posts,
    listeners,
    fetchImpl,
    win,
    setTimer: (fn, ms) => {
      const h = { fn, ms, cleared: false };
      timers.push(h);
      return h;
    },
    clearTimer: (h) => {
      h.cleared = true;
    },
  };
}

const armed = () => {
  const p = createFrameProbe({ now: () => 0 });
  p.armed = true;
  return p;
};

test('not armed or probe off: the reporter is a no-op (no fetch, no timer, no listener)', () => {
  const env = fakeEnv();
  const eng = fakeEngine();
  const off = createFrameProbe({ now: () => 0 }); // armed = false
  const h1 = startProbeReport({ engine: eng, matchId: 1, probe: off, ...env });
  eng.emit({ playing: true });
  h1.stop();
  assert.equal(env.posts.length, 0);
  assert.equal(env.timers.length, 0);
  assert.equal(env.listeners.size, 0);
  assert.equal(eng.subs.size, 0, 'no subscription was made');

  const disabled = armed();
  disabled.enabled = false;
  const h2 = startProbeReport({ engine: eng, matchId: 1, probe: disabled, ...env });
  eng.emit({ playing: true });
  h2.stop();
  assert.equal(env.posts.length, 0);
  assert.equal(env.timers.length, 0);
});

test('armed: 10 s and 30 s reports after play start, then a close report on stop', () => {
  let now = 1000;
  const env = fakeEnv();
  const eng = fakeEngine();
  const probe = armed();
  const h = startProbeReport({
    engine: eng,
    matchId: 42,
    probe,
    now: () => now,
    environment: () => ({ canvas: { w: 800, h: 600 } }),
    ...env,
  });
  eng.emit({ playing: false });
  assert.deepEqual(env.timers.map((t) => t.ms), [5000], 'only the fallback clock before play');
  now = 1500;
  eng.emit({ playing: true });
  assert.deepEqual(env.timers.filter((t) => !t.cleared).map((t) => t.ms), [10000, 30000]);
  env.timers.find((t) => t.ms === 10000).fn();
  assert.equal(env.posts.length, 1);
  const r = env.posts[0].body;
  assert.equal(env.posts[0].url, '/api/probe/report');
  assert.equal(r.reason, '10s');
  assert.equal(r.matchId, '42');
  assert.equal(r.playStarted, true);
  assert.equal(r.environment.canvas.w, 800);
  h.stop('close');
  assert.equal(env.posts.at(-1).body.reason, 'close');
  assert.equal(env.timers.every((t) => t.cleared), true, 'timers cleared on stop');
  assert.equal(env.listeners.size, 0, 'beforeunload listener removed');
  assert.equal(eng.subs.size, 0, 'engine subscription removed');
});

test('exit: the backend exit time schedules an "exit" report after play start', async () => {
  const env = fakeEnv({ config: { exitAfterSec: 20 } });
  const eng = fakeEngine();
  const h = startProbeReport({ engine: eng, matchId: 'm', probe: armed(), now: () => 0, ...env });
  await new Promise((r) => setTimeout(r, 0)); // config resolves
  eng.emit({ playing: true });
  const ms = env.timers.map((t) => t.ms);
  assert.ok(ms.includes(20000), `exit timer at 20 s, got ${ms}`);
  h.stop();
});

test('unload: beforeunload sends an "unload" report', () => {
  const env = fakeEnv();
  const eng = fakeEngine();
  const h = startProbeReport({ engine: eng, matchId: 'm', probe: armed(), now: () => 0, ...env });
  env.listeners.get('beforeunload')();
  assert.equal(env.posts.at(-1).body.reason, 'unload');
  assert.equal(env.posts.at(-1).body.playStarted, false);
  h.stop();
});

test('buildProbeReport: top-level keys and the bounded timeline', () => {
  let t = 0;
  const probe = createFrameProbe({ now: () => t });
  probe.notePlayStart();
  t = 16;
  probe.mark('radar.hit', 1.2345);
  probe.recordFrame(16.6);
  const rep = buildProbeReport({ reason: '10s', matchId: 7, sinceMs: 10000.123, playStarted: true, environment: { dpr: 2 }, probe });
  assert.deepEqual(Object.keys(rep).sort(), [
    'environment',
    'markEvents',
    'matchId',
    'playStarted',
    'reason',
    'schema',
    'sinceMs',
    'summary',
    'timeline',
  ]);
  assert.equal(rep.schema, 1);
  assert.equal(rep.matchId, '7');
  assert.equal(rep.sinceMs, 10000.12);
  assert.ok(rep.summary.phases && rep.summary.marks, 'phases and marks ride in summary');
  assert.equal(rep.timeline.frames[0].marks[0].name, 'radar.hit');
  assert.equal(rep.timeline.frames[0].marks[0].ms, 1.23);
  assert.equal(JSON.parse(JSON.stringify(rep)).timeline.frames.length, 1);
});

test('fallback: no play within 5 s of engine-ready starts the clock anyway (playStarted false)', () => {
  let now = 100;
  const env = fakeEnv();
  const eng = fakeEngine();
  const h = startProbeReport({ engine: eng, matchId: 'f', probe: armed(), now: () => now, ...env });
  eng.emit({ playing: false });
  now = 5100;
  env.timers.find((t) => t.ms === 5000).fn(); // the fallback fires
  now = 15100;
  env.timers.find((t) => t.ms === 10000).fn();
  const r = env.posts.at(-1).body;
  assert.equal(r.reason, '10s');
  assert.equal(r.playStarted, false);
  assert.equal(r.sinceMs, 10000, 'clock origin is engine-ready');
  h.stop();
  assert.equal(env.posts.at(-1).body.playStarted, false);
});

test('fallback: a play that starts after the fallback does not restart the clock', () => {
  let now = 0;
  const env = fakeEnv();
  const eng = fakeEngine();
  const h = startProbeReport({ engine: eng, matchId: 'g', probe: armed(), now: () => now, ...env });
  now = 5000;
  env.timers.find((t) => t.ms === 5000).fn();
  now = 7000;
  eng.emit({ playing: true });
  assert.deepEqual(env.timers.filter((t) => !t.cleared).map((t) => t.ms), [10000, 30000]);
  h.stop();
  assert.equal(env.posts.at(-1).body.playStarted, true);
  assert.equal(env.posts.at(-1).body.sinceMs, 2000, 'still measured from the fallback origin');
});

test('sendProbeReport: keepalive only for bodies under the 64 KiB keepalive limit', async () => {
  const seen = [];
  const fetchImpl = (url, init) => {
    seen.push(init);
    return Promise.resolve({ ok: true });
  };
  const small = { reason: 'exit', pad: '' };
  await sendProbeReport(small, fetchImpl);
  await sendProbeReport({ reason: 'exit', pad: 'x'.repeat(PROBE_KEEPALIVE_MAX_BYTES + 10) }, fetchImpl);
  assert.equal(seen[0].keepalive, true);
  assert.equal(seen[1].keepalive, false, 'a big report must not use keepalive (the engine would refuse it)');
  assert.equal(seen[1].method, 'POST');
});

test('pagehide also sends one compact unload report (beforeunload then pagehide = one report)', () => {
  const env = fakeEnv();
  const eng = fakeEngine();
  const h = startProbeReport({ engine: eng, matchId: 'm', probe: armed(), now: () => 0, ...env });
  assert.ok(env.listeners.has('pagehide'), 'pagehide listener armed');
  env.listeners.get('pagehide')();
  env.listeners.get('beforeunload')?.();
  const unloads = env.posts.filter((p) => p.body.reason === 'unload');
  assert.equal(unloads.length, 1);
  assert.equal(unloads[0].body.compact, true);
  h.stop();
  assert.equal(env.listeners.size, 0, 'both page listeners removed on stop');
});

test('unload: the compact report fits the keepalive limit even after a long session', () => {
  let t = 0;
  const probe = createFrameProbe({ now: () => t });
  probe.armed = true;
  probe.notePlayStart();
  for (let i = 0; i < 3000; i++) {
    t += 16;
    probe.mark('replay.draw', 1.5);
    probe.recordFrame(16);
  }
  const env = fakeEnv();
  const eng = fakeEngine();
  const h = startProbeReport({ engine: eng, matchId: 'm', probe, now: () => t, ...env });
  eng.emit({ playing: true });
  env.listeners.get('pagehide')();
  const body = JSON.stringify(env.posts.at(-1).body);
  assert.ok(body.length <= PROBE_KEEPALIVE_MAX_BYTES, `compact unload is ${body.length} bytes`);
  assert.deepEqual(env.posts.at(-1).body.timeline.frames, []);
  h.stop();
});

test('each open gets its own reporter and a clean probe (samples reset per open)', () => {
  let t = 0;
  const probe = createFrameProbe({ now: () => t });
  probe.armed = true;
  // Open 1: some samples, then its teardown (close) report.
  const env1 = fakeEnv();
  const eng1 = fakeEngine();
  probe.recordDraw(7); // before the open: dropped by the open's reset
  const h1 = startProbeReport({ engine: eng1, matchId: 1, probe, now: () => t, ...env1 });
  probe.recordDraw(9);
  h1.stop('close');
  const first = env1.posts.at(-1).body;
  assert.equal(first.reason, 'close');
  assert.equal(first.summary.draws.count, 1, 'open 1 reports its own draws (the pre-open sample was reset away)');
  // Open 2 on the same probe: starts from zero, not from open 1's samples.
  const env2 = fakeEnv();
  const eng2 = fakeEngine();
  const h2 = startProbeReport({ engine: eng2, matchId: 2, probe, now: () => t, ...env2 });
  h2.stop('close');
  const second = env2.posts.at(-1).body;
  assert.equal(second.matchId, '2');
  assert.equal(second.summary.draws.count, 0, 'open 2 starts clean');
});
