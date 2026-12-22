// Tests for lib/replay/switchprobe.js — the dev-only top-level switch driver:
// the config parse, the step list, the per-window frame summary, and the full
// sequence (open → library → match) with its marks and the one final report.
// Pure: a fake clock drives the timers and the rAF ticks.
// Run: node --test src/lib/replay/switchprobe.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import {
  SWITCH_OPEN_AFTER_MS,
  SWITCH_SETTLE_MS,
  SWITCH_WINDOW_MS,
  buildSwitchSection,
  createSwitchProbe,
  parseSwitchCfg,
  summarizeWindow,
  switchSteps,
} from './switchprobe.js';

// fakeClock — a virtual clock: timers and rAF ticks run in due order when
// advance() moves time forward. rAF fires every 16 ms.
function fakeClock() {
  let t = 0;
  let seq = 0;
  let queue = [];
  const cancelled = new Set();
  return {
    now: () => t,
    setTimer(fn, ms) {
      const id = ++seq;
      queue.push({ id, due: t + ms, fn });
      return id;
    },
    clearTimer(id) {
      cancelled.add(id);
    },
    raf(fn) {
      const id = ++seq;
      queue.push({ id, due: t + 16, fn: () => fn(t) });
      return id;
    },
    caf(id) {
      cancelled.add(id);
    },
    advance(ms) {
      const end = t + ms;
      for (;;) {
        queue = queue.filter((q) => !cancelled.has(q.id));
        const next = queue.filter((q) => q.due <= end).sort((a, b) => a.due - b.due || a.id - b.id)[0];
        if (!next) break;
        queue = queue.filter((q) => q !== next);
        t = next.due;
        next.fn();
      }
      t = end;
    },
  };
}

test('parseSwitchCfg: a decimal match id only', () => {
  assert.deepEqual(parseSwitchCfg({ matchId: '7' }), { matchId: '7' });
  assert.equal(parseSwitchCfg({ matchId: '' }), null);
  assert.equal(parseSwitchCfg({ matchId: '7a' }), null);
  assert.equal(parseSwitchCfg({ matchId: 7 }), null);
  assert.equal(parseSwitchCfg(null), null);
});

test('switchSteps: match, library, match, in that order', () => {
  assert.deepEqual(switchSteps('42'), [
    { name: 'open', hash: '#/match/42' },
    { name: 'toLibrary', hash: '#/' },
    { name: 'toMatch', hash: '#/match/42' },
  ]);
});

test('summarizeWindow: count, median, p95, max, jank over the window only', () => {
  const samples = [
    { t: 100, ms: 16 },
    { t: 200, ms: 16 },
    { t: 300, ms: 30 },
    { t: 400, ms: 16 },
    { t: 500, ms: 50 },
    { t: 9000, ms: 999 }, // outside the window
  ];
  const s = summarizeWindow(samples, 100, 500);
  assert.equal(s.n, 5);
  assert.equal(s.medianMs, 16);
  assert.equal(s.p95Ms, 50);
  assert.equal(s.maxMs, 50);
  assert.equal(s.jank, 2); // 30 and 50 are >= 25
});

test('summarizeWindow: an empty window has null values', () => {
  assert.deepEqual(summarizeWindow([], 0, 10), { n: 0, medianMs: null, p95Ms: null, maxMs: null, jank: 0 });
});

test('buildSwitchSection: duration and the window summary per step', () => {
  const out = buildSwitchSection(
    [{ name: 'toLibrary', startMs: 5000, endMs: 7000 }],
    [{ t: 5100, ms: 40 }],
  );
  assert.deepEqual(out, [
    {
      name: 'toLibrary',
      startMs: 5000,
      endMs: 7000,
      durationMs: 2000,
      frames: { n: 1, medianMs: 40, p95Ms: 40, maxMs: 40, jank: 1 },
    },
  ]);
});

test('sequence: three windows, marks at each start and end, one exit report', () => {
  const clk = fakeClock();
  const hashes = [];
  const marks = [];
  const sent = [];
  const fetched = [];
  const probe = createSwitchProbe({
    mark: (n) => marks.push(n),
    setHash: (h) => hashes.push(h),
    setTimer: clk.setTimer,
    clearTimer: clk.clearTimer,
    raf: clk.raf,
    caf: clk.caf,
    now: clk.now,
    fetchImpl: (url) => {
      fetched.push(url);
      return Promise.resolve({ ok: true });
    },
    send: (r) => sent.push(r),
    environment: () => ({}),
  });

  probe.arm({ matchId: '7' });
  assert.equal(probe.started, true);

  clk.advance(SWITCH_OPEN_AFTER_MS - 1);
  assert.deepEqual(hashes, [], 'nothing before the open step');
  clk.advance(1);
  assert.deepEqual(hashes, ['#/match/7']);
  assert.deepEqual(fetched, ['/api/probe/config'], 'match-route handshake');

  clk.advance(SWITCH_SETTLE_MS);
  assert.deepEqual(hashes, ['#/match/7', '#/']);
  clk.advance(SWITCH_SETTLE_MS);
  assert.deepEqual(hashes, ['#/match/7', '#/', '#/match/7']);
  assert.equal(sent.length, 0, 'report waits for the last window');

  clk.advance(SWITCH_WINDOW_MS);
  assert.equal(sent.length, 1, 'exactly one report');
  const r = sent[0];
  assert.equal(r.reason, 'exit');
  assert.equal(r.matchId, '7');
  assert.equal(r.playStarted, false);
  assert.equal(r.sinceMs, null);
  assert.deepEqual(
    r.switches.steps.map((s) => s.name),
    ['open', 'toLibrary', 'toMatch'],
  );
  for (const s of r.switches.steps) {
    assert.equal(s.durationMs, SWITCH_WINDOW_MS, s.name);
    assert.ok(s.frames.n > 0, `${s.name} has frames`);
  }
  assert.deepEqual(
    r.switches.marks.map((m) => m.name),
    [
      'switch.open.start',
      'switch.open.end',
      'switch.toLibrary.start',
      'switch.toLibrary.end',
      'switch.toMatch.start',
      'switch.toMatch.end',
    ],
  );
  assert.deepEqual(marks, r.switches.marks.map((m) => m.name), 'count marks mirror the list');
  assert.ok(r.summary, 'the usual summary is still carried');
  assert.ok(r.timeline, 'the usual timeline is still carried');
  // the sampler stopped with the report: no more ticks are kept
  const kept = r.switches.steps.reduce((n, s) => n + s.frames.n, 0);
  clk.advance(1000);
  assert.equal(sent.length, 1);
  assert.equal(r.switches.steps.reduce((n, s) => n + s.frames.n, 0), kept);
});

test('arm: an invalid or missing config does nothing', () => {
  const clk = fakeClock();
  const hashes = [];
  const probe = createSwitchProbe({
    setHash: (h) => hashes.push(h),
    setTimer: clk.setTimer,
    clearTimer: clk.clearTimer,
    raf: clk.raf,
    caf: clk.caf,
    now: clk.now,
    fetchImpl: () => Promise.resolve({ ok: true }),
    send: () => assert.fail('no report when off'),
  });
  probe.arm({ matchId: '' });
  probe.arm(null);
  clk.advance(20000);
  assert.deepEqual(hashes, []);
  assert.equal(probe.started, false);
});

test('parseSwitchCfg: only ASCII decimal digits; anything else is off', () => {
  assert.equal(parseSwitchCfg({ matchId: '1x' }), null);
  assert.equal(parseSwitchCfg({ matchId: 'x1' }), null);
  assert.equal(parseSwitchCfg({ matchId: ' 7' }), null);
  assert.equal(parseSwitchCfg({ matchId: '\u0663' }), null, 'Arabic-Indic digit is not a match id');
  assert.equal(parseSwitchCfg({}), null);
  assert.deepEqual(parseSwitchCfg({ matchId: '0' }), { matchId: '0' });
});

test('stop() before the open step: no hash change, no report', () => {
  const clk = fakeClock();
  const hashes = [];
  const probe = createSwitchProbe({
    setHash: (h) => hashes.push(h),
    setTimer: clk.setTimer,
    clearTimer: clk.clearTimer,
    raf: clk.raf,
    caf: clk.caf,
    now: clk.now,
    fetchImpl: () => Promise.resolve({ ok: true }),
    send: () => assert.fail('no report after stop'),
  });
  probe.arm({ matchId: '7' });
  clk.advance(SWITCH_OPEN_AFTER_MS - 1);
  probe.stop();
  clk.advance(20000);
  assert.deepEqual(hashes, []);
});

test('arm twice starts the sequence once', () => {
  const clk = fakeClock();
  const hashes = [];
  const probe = createSwitchProbe({
    setHash: (h) => hashes.push(h),
    setTimer: clk.setTimer,
    clearTimer: clk.clearTimer,
    raf: clk.raf,
    caf: clk.caf,
    now: clk.now,
    fetchImpl: () => Promise.resolve({ ok: true }),
    send: () => {},
  });
  probe.arm({ matchId: '7' });
  probe.arm({ matchId: '8' });
  clk.advance(SWITCH_OPEN_AFTER_MS);
  assert.deepEqual(hashes, ['#/match/7']);
});
