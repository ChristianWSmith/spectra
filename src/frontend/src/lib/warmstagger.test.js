// warmstagger.test.js — staggerWarm (lib/warm.js) is THE staggered warm walk the
// tab, sub-tab and expandable-row pre-mounts share: it applies the queue in order,
// one item per step at the caller's delay, and the cancel an effect's cleanup runs
// stops it for good. The walks are real timers, so each test waits its own steps.
//   (a) every item applies, in queue order;
//   (b) each item waits its own delay (delayOf), and stepMs is the flat step;
//   (c) cancel clears the pending timer (and a false isCurrent stops it the same way);
//   (d) a cancelled walk is superseded by a fresh one (an effect re-run restarts it);
//   (e) a re-run queue the caller dedupes applies each item exactly once.
import test from 'node:test';
import assert from 'node:assert/strict';
import { staggerWarm, PREMOUNT_ROW_STEP_MS } from './warm.js';

const wait = (ms) => new Promise((r) => setTimeout(r, ms));
// setTimeout may fire up to ~2 ms early (libuv's high-resolution clock truncates
// to milliseconds), so the timing assertions below allow that much scheduling
// slack: they prove each item WAITED its step, not that the clock is exact.
const SLACK_MS = 2;

test('(a) the walk applies every item of the queue, in order', async () => {
  const applied = [];
  staggerWarm(['a', 'b', 'c', 'd'], { stepMs: 20, apply: (x) => applied.push(x) });
  await wait(200);
  assert.deepEqual(applied, ['a', 'b', 'c', 'd']);
});

test('(b) each item waits its own delay (delayOf); stepMs is the flat step', async () => {
  const t0 = Date.now();
  const flat = [];
  staggerWarm(['a', 'b'], { stepMs: 30, apply: () => flat.push(Date.now() - t0) });
  await wait(140);
  assert.equal(flat.length, 2, 'both items applied');
  assert.ok(flat[0] >= 30 - SLACK_MS, `the first item waited the step (${flat[0]} ms)`);
  assert.ok(flat[1] - flat[0] >= 30 - SLACK_MS, `each next item waited the step (${flat[1] - flat[0]} ms)`);

  const t1 = Date.now();
  const perItem = [];
  staggerWarm([{ kind: 'tab' }, { kind: 'sub' }], {
    delayOf: (item) => (item.kind === 'tab' ? 40 : 90),
    apply: (item) => perItem.push([item.kind, Date.now() - t1]),
  });
  await wait(240);
  assert.deepEqual(
    perItem.map(([k]) => k),
    ['tab', 'sub'],
    'the queue applies in order',
  );
  assert.ok(perItem[0][1] >= 40 - SLACK_MS, `the first item waited its own delay (${perItem[0][1]} ms)`);
  assert.ok(perItem[1][1] - perItem[0][1] >= 90 - SLACK_MS, `the next item waited the delay named for it (${perItem[1][1] - perItem[0][1]} ms)`);
});

test('(c) cancel clears the pending timer and stops the walk; a false isCurrent stops it too', async () => {
  const applied = [];
  const cancel = staggerWarm(['a', 'b', 'c', 'd'], { stepMs: 30, apply: (x) => applied.push(x) });
  await wait(45); // 'a' has applied, 'b' is pending
  cancel();
  await wait(150);
  assert.deepEqual(applied, ['a'], `the walk stopped at the cancel (${applied})`);

  const gated = [];
  let current = true;
  staggerWarm(['a', 'b', 'c'], {
    stepMs: 30,
    apply: (x) => gated.push(x),
    isCurrent: () => current,
  });
  await wait(45);
  current = false;
  await wait(120);
  assert.deepEqual(gated, ['a'], `a false isCurrent stops the walk where it stands (${gated})`);
});

test('(d) a cancelled walk is superseded by a fresh one (an effect re-run restarts the stagger)', async () => {
  const applied = [];
  const cancel = staggerWarm(['a', 'b', 'c'], { stepMs: 30, apply: (x) => applied.push(x) });
  await wait(45);
  cancel();
  // The re-run builds its queue over what the cancelled walk left: 'b' applies again
  // only because the caller's queue says so — the walk itself never skips or repeats.
  staggerWarm(['b', 'c'], { stepMs: 30, apply: (x) => applied.push(x) });
  await wait(160);
  assert.deepEqual(applied, ['a', 'b', 'c']);
});

test('(e) a re-run queue the caller dedupes applies each item exactly once', async () => {
  const started = new Set();
  const applied = [];
  const walk = (queue) =>
    staggerWarm(
      queue.filter((x) => !started.has(x)),
      {
        stepMs: 20,
        apply: (x) => {
          started.add(x);
          applied.push(x);
        },
      },
    );
  const cancel = walk(['a', 'b', 'c']);
  await wait(45);
  cancel();
  walk(['a', 'b', 'c', 'd']); // the caller's queue names every round again
  await wait(200);
  assert.deepEqual(applied, ['a', 'b', 'c', 'd'], `no read twice, none skipped (${applied})`);
  assert.equal(new Set(applied).size, applied.length, 'each item applied exactly once');
  // The row step itself travels with the walk's callers (premountconstants.test.js pins the tables).
  assert.equal(PREMOUNT_ROW_STEP_MS, 150);
});
