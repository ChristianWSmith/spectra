// warmstagger.test.js — staggerWarm (lib/warm.js) is THE staggered warm walk the
// tab, sub-tab and expandable-row pre-mounts share. It applies the queue in order,
// one item per step; the gap after an item is the adaptive gap (its measured cost,
// the shared frame), so a heavy item lengthens the wait after it. The cancel an
// effect's cleanup runs stops the walk for good.
//   (a) every item applies, in queue order;
//   (b) the gap follows the measured cost: after a heavy item the next waits about
//       that cost (a 50% share, rho = 1), and a light item does not wait;
//   (c) cancel (from outside, or from inside an apply) stops the walk for good; a
//       false isCurrent stops it too;
//   (d) a cancelled walk is superseded by a fresh one (an effect re-run restarts it);
//   (e) a re-run queue the caller dedupes applies each item exactly once;
//   (f) flush runs inside the timed step, so a render counts toward the gap.
import test from 'node:test';
import assert from 'node:assert/strict';
import { staggerWarm } from './warm.js';

const wait = (ms) => new Promise((r) => setTimeout(r, ms));
// setTimeout may fire up to ~2 ms early (libuv's high-resolution clock truncates
// to milliseconds), so the timing assertions allow that much scheduling slack.
const SLACK_MS = 2;
// Busy-wait: the apply's cost, held on the main thread as a render would be.
const burn = (ms) => {
  const end = performance.now() + ms;
  while (performance.now() < end);
};

test('(a) the walk applies every item of the queue, in order', async () => {
  const applied = [];
  staggerWarm(['a', 'b', 'c', 'd'], { apply: (x) => applied.push(x) });
  await wait(100);
  assert.deepEqual(applied, ['a', 'b', 'c', 'd']);
});

test('(b) the gap after a heavy item follows its measured cost; a light item does not wait', async () => {
  const at = [];
  const t0 = performance.now();
  staggerWarm(['heavy', 'light', 'light2'], {
    apply: (x) => {
      at.push([x, performance.now() - t0]);
      if (x === 'heavy') burn(40);
    },
  });
  await wait(200);
  assert.deepEqual(at.map(([x]) => x), ['heavy', 'light', 'light2'], 'the queue applies in order');
  const gapAfterHeavy = at[1][1] - at[0][1];
  assert.ok(gapAfterHeavy >= 40 - SLACK_MS, `the next item waited the heavy item's cost (${gapAfterHeavy} ms)`);
  const gapAfterLight = at[2][1] - at[1][1];
  assert.ok(gapAfterLight < 40, `a light item does not wait the heavy gap (${gapAfterLight} ms)`);
});

test('(c) cancel from outside stops the walk; cancel from inside an apply stops it at once', async () => {
  const applied = [];
  const cancel = staggerWarm(['a', 'b', 'c', 'd'], { apply: (x) => applied.push(x) });
  cancel();
  await wait(60);
  assert.deepEqual(applied, [], 'a cancelled walk applies nothing further');

  const self = [];
  let stop = () => {};
  stop = staggerWarm(['a', 'b', 'c'], {
    apply: (x) => {
      self.push(x);
      if (x === 'a') stop();
    },
  });
  await wait(60);
  assert.deepEqual(self, ['a'], 'the walk stopped where its first item was applied');
});

test('(c) a false isCurrent stops the walk where it stands', async () => {
  const gated = [];
  let current = true;
  staggerWarm(['a', 'b', 'c'], {
    apply: (x) => {
      gated.push(x);
      if (x === 'a') current = false;
    },
    isCurrent: () => current,
  });
  await wait(60);
  assert.deepEqual(gated, ['a'], `a false isCurrent stops the walk where it stands (${gated})`);
});

test('(d) a cancelled walk is superseded by a fresh one (an effect re-run restarts the stagger)', async () => {
  const applied = [];
  let cancel = () => {};
  cancel = staggerWarm(['a', 'b', 'c'], {
    apply: (x) => {
      applied.push(x);
      if (x === 'a') cancel();
    },
  });
  // The re-run builds its queue over what the cancelled walk left: 'b' applies again
  // only because the caller's queue says so; the walk itself never skips or repeats.
  staggerWarm(['b', 'c'], { apply: (x) => applied.push(x) });
  await wait(80);
  assert.deepEqual(applied, ['a', 'b', 'c']);
});

test('(e) a re-run queue the caller dedupes applies each item exactly once', async () => {
  const started = new Set();
  const applied = [];
  let cancel = () => {};
  const walk = (queue, onApply = () => {}) =>
    staggerWarm(
      queue.filter((x) => !started.has(x)),
      {
        apply: (x) => {
          started.add(x);
          applied.push(x);
          onApply(x);
        },
      },
    );
  cancel = walk(['a', 'b', 'c'], (x) => {
    if (x === 'a') {
      // the effect re-runs right after the first item: the walk is cancelled and the
      // caller's queue, naming every round again, is built over what has started
      cancel();
      walk(['a', 'b', 'c', 'd']);
    }
  });
  await wait(120);
  assert.deepEqual(applied, ['a', 'b', 'c', 'd'], `no read twice, none skipped (${applied})`);
  assert.equal(new Set(applied).size, applied.length, 'each item applied exactly once');
});

test('(f) flush runs inside the timed step, so a render counts toward the gap', async () => {
  const at = [];
  const t0 = performance.now();
  staggerWarm(['a', 'b'], {
    apply: (x) => at.push([x, performance.now() - t0]),
    flush: () => burn(30), // the render of the item just applied
  });
  await wait(150);
  assert.deepEqual(at.map(([x]) => x), ['a', 'b']);
  assert.ok(at[1][1] - at[0][1] >= 30 - SLACK_MS, `the flushed render is the gap's cost (${at[1][1] - at[0][1]} ms)`);
});
