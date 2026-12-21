// Tests for lib/replay/closereopenprobe.js — the dev-only close-and-reopen
// driver: the schedule parse, the first-play start, the marks recorded before
// the close and queued across it, and the AudioContext states read after the
// teardown. Pure: injected timers, hash, marks and audio source.
// Run: node --test src/lib/replay/closereopenprobe.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { createCloseReopenProbe, parseCloseReopen } from './closereopenprobe.js';

function env() {
  const timers = [];
  const marks = [];
  const hashes = [];
  const probe = createCloseReopenProbe({
    mark: (n) => marks.push(n),
    setHash: (h) => hashes.push(h),
    getHash: () => '#/replay/1?probe=1',
    setTimer: (fn, ms) => {
      timers.push({ fn, ms });
      return timers.length - 1;
    },
    clearTimer: () => {},
  });
  // run the timers due at ms (in order of ms), like a scheduler would
  const fire = (ms) => {
    for (const t of timers.filter((x) => x.ms === ms && !x.done)) {
      t.done = true;
      t.fn();
    }
  };
  return { probe, timers, marks, hashes, fire };
}

test('parseCloseReopen: valid 0 < close < reopen only', () => {
  assert.deepEqual(parseCloseReopen({ closeAfterSec: 8, reopenAfterSec: 15 }), {
    closeAfterSec: 8,
    reopenAfterSec: 15,
  });
  assert.equal(parseCloseReopen({ closeAfterSec: 0, reopenAfterSec: 15 }), null);
  assert.equal(parseCloseReopen({ closeAfterSec: 15, reopenAfterSec: 8 }), null);
  assert.equal(parseCloseReopen({ closeAfterSec: 8, reopenAfterSec: 8 }), null);
  assert.equal(parseCloseReopen(null), null);
  assert.equal(parseCloseReopen({}), null);
});

test('unarmed or never played: nothing is scheduled', () => {
  const { probe, timers } = env();
  probe.onPlayStart();
  probe.arm({ closeAfterSec: 8, reopenAfterSec: 15 }); // armed after play is still ok to start later
  assert.equal(timers.length, 0);
});

test('first play arms the close and reopen; a second play does not reschedule', () => {
  const { probe, timers } = env();
  probe.arm({ closeAfterSec: 8, reopenAfterSec: 15 });
  probe.onPlayStart();
  probe.onPlayStart();
  assert.deepEqual(timers.map((t) => t.ms), [8000, 15000]);
});

test('close marks and navigates away; reopen navigates back to the replay hash', () => {
  const { probe, marks, hashes, fire } = env();
  const audio = { voice: { getCtx: () => ({ state: 'running' }) }, sfx: null };
  probe.setAudioSource(() => audio);
  probe.arm({ closeAfterSec: 8, reopenAfterSec: 15 });
  probe.onPlayStart();
  fire(8000);
  assert.deepEqual(hashes, ['#/']);
  assert.ok(marks.includes('cycle.close'));
  assert.ok(marks.includes('cycle.pre.voice.on'));
  assert.ok(marks.includes('cycle.pre.sfx.off'));
  assert.ok(marks.includes('cycle.pre.ctx-voice.running'));
  assert.ok(marks.includes('cycle.pre.ctx-sfx.none'));
  fire(15000);
  assert.deepEqual(hashes, ['#/', '#/replay/1?probe=1']);
  assert.equal(probe.phase, 'closed');
});

test('post-close AudioContext state is read after the teardown and flushed at the next open', () => {
  const { probe, marks, fire } = env();
  const ctx = { state: 'running' };
  probe.setAudioSource(() => ({ voice: { getCtx: () => ctx }, sfx: null }));
  probe.arm({ closeAfterSec: 8, reopenAfterSec: 15 });
  probe.onPlayStart();
  fire(8000);
  // the engine's destroy() closes its context; the 500 ms read sees it
  ctx.state = 'closed';
  fire(500);
  const before = marks.length;
  fire(15000);
  assert.equal(marks.length, before, 'queued marks are not recorded until the replay opens');
  probe.onReplayOpen();
  assert.ok(marks.includes('cycle.post.ctx-voice.closed'));
  assert.ok(marks.includes('cycle.post.voice.off'));
  assert.ok(marks.includes('cycle.reopen'));
  assert.equal(probe.phase, 'reopened');
  probe.onReplayOpen(); // a later open flushes nothing more
  assert.equal(marks.filter((m) => m === 'cycle.reopen').length, 1);
});

test('arm hooks.close replaces the navigate-only close (the app teardown path)', () => {
  const { probe, hashes, marks, fire } = env();
  let closed = 0;
  probe.arm({ closeAfterSec: 8, reopenAfterSec: 15 }, { close: () => closed++ });
  probe.onPlayStart();
  fire(8000);
  assert.equal(closed, 1);
  assert.deepEqual(hashes, [], 'the hook owns the close; no extra navigation from the driver');
  assert.ok(marks.includes('cycle.close'));
  fire(15000);
  assert.deepEqual(hashes, ['#/replay/1?probe=1']);
});
