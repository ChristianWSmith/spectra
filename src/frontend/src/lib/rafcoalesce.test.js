// rafcoalesce.test.js — the burst-coalescing seam behind the three radar
// surfaces' redraws (HeatmapLayer, ZonesRadar, ZoneSetEditor).
//
// The contract pinned here is what keeps the DOM harnesses' synchronous pins
// honest while a wheel/trackpad burst collapses to one paint per frame:
// the first mark of a frame paints synchronously, later marks before the
// frame fires collapse into ONE coalesced paint, marks after the flush paint
// synchronously again, and cancel drops the pending frame.
import test from 'node:test';
import assert from 'node:assert/strict';
import { rafCoalesce } from './rafcoalesce.js';

// A controllable frame queue standing in for the browser's rAF: tests run the
// queued callbacks by hand (frame() below), so no timing is involved.
function withFrame(fn) {
  const queued = [];
  let nextId = 0;
  const savedRaf = globalThis.requestAnimationFrame;
  const savedCaf = globalThis.cancelAnimationFrame;
  globalThis.requestAnimationFrame = (cb) => {
    queued.push({ id: ++nextId, cb });
    return nextId;
  };
  globalThis.cancelAnimationFrame = (id) => {
    const i = queued.findIndex((q) => q.id === id);
    if (i >= 0) queued.splice(i, 1);
  };
  try {
    fn({
      // Run every pending frame callback (what one animation frame does).
      frame: () => queued.splice(0).forEach((q) => q.cb()),
      pending: () => queued.length,
    });
  } finally {
    globalThis.requestAnimationFrame = savedRaf;
    globalThis.cancelAnimationFrame = savedCaf;
  }
}

test('N synchronous marks paint twice: the first sync, one coalesced for the burst', () => {
  withFrame(({ frame }) => {
    let paints = 0;
    const c = rafCoalesce(() => paints++);
    for (let i = 0; i < 5; i++) c.mark();
    assert.equal(paints, 1, 'the first mark of the frame paints synchronously');
    frame();
    assert.equal(paints, 2, 'the frame callback paints ONCE for the whole burst');
    frame(); // a second, empty frame draws nothing
    assert.equal(paints, 2, 'a frame with no marks in between paints nothing');
  });
});

test('a mark after the flush paints synchronously again (the window re-arms)', () => {
  withFrame(({ frame }) => {
    let paints = 0;
    const c = rafCoalesce(() => paints++);
    c.mark();
    frame();
    assert.equal(paints, 1);
    c.mark(); // no frame armed: sync paint, exactly like the first mark
    assert.equal(paints, 2, 'a post-flush mark paints synchronously');
    frame();
    assert.equal(paints, 2, 'its frame carries no further marks: nothing more to paint');
  });
});

test('a single mark paints once and its frame adds nothing', () => {
  withFrame(({ frame }) => {
    let paints = 0;
    const c = rafCoalesce(() => paints++);
    c.mark();
    assert.equal(paints, 1, 'one event, one synchronous paint (the pin behavior)');
    frame();
    assert.equal(paints, 1, 'the empty frame never re-paints');
  });
});

test('cancel drops the pending frame; a later mark paints synchronously', () => {
  withFrame(({ frame, pending }) => {
    let paints = 0;
    const c = rafCoalesce(() => paints++);
    c.mark(); // paints sync and arms the frame
    c.mark(); // dirty, waiting on the frame
    c.cancel(); // unmount: the armed frame is gone
    assert.equal(pending(), 0, 'no frame callback survives cancel');
    frame(); // even a stray run paints nothing
    assert.equal(paints, 1, 'the cancelled burst never coalesces');
    c.mark(); // state was reset: sync paint again
    assert.equal(paints, 2, 'after cancel the first mark paints synchronously');
  });
});

test('marks interleaved with frames never paint more than once per frame', () => {
  withFrame(({ frame }) => {
    let paints = 0;
    const c = rafCoalesce(() => paints++);
    // A gesture pattern: bursts separated by real frames.
    c.mark();
    c.mark();
    c.mark();
    frame();
    c.mark();
    frame();
    c.mark();
    c.mark();
    frame();
    // burst 1: sync + coalesced (2); burst 2: sync only, its frame empty (1);
    // burst 3: sync + coalesced (2).
    assert.equal(paints, 5, 'three bursts over three frames never paint more than once per frame');
  });
});
