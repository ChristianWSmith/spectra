// Tests for componentruntime/compileclient.js — the busy count of the compile
// worker. A pending compile must settle on every path: a reply that names no
// compile, and a postMessage that throws before the message leaves. Either
// would otherwise leave the count up and the work indicator lit.
// Run: node --test src/lib/componentruntime/compileclient.test.js   (from frontend/)
import test from 'node:test';
import assert from 'node:assert/strict';

import { compileWork, subscribeCompiles, setCompileWorkerFactory, cancelCompiles } from './compileclient.js';

// A worker double: records the posted messages; postMessage can be told to throw.
function fakeWorker({ throwOnPost = false } = {}) {
  const w = {
    posted: [],
    terminated: false,
    onmessage: null,
    onerror: null,
    postMessage(msg) {
      if (throwOnPost) throw new Error('could not clone');
      w.posted.push(msg);
    },
    terminate() {
      w.terminated = true;
    },
  };
  return w;
}

let busy = null;
subscribeCompiles((on) => (busy = on));

test.afterEach(() => {
  cancelCompiles();
  setCompileWorkerFactory(null);
});

test('a reply without an id settles every pending compile and releases the busy count', async () => {
  const w = fakeWorker();
  setCompileWorkerFactory(() => w);
  const first = compileWork('a', 'a.spectra', { quiet: true });
  const second = compileWork('b', 'b.spectra', { quiet: true });
  assert.equal(busy, true, 'two compiles pending');

  w.onmessage({ data: {} });
  await assert.rejects(first, /without an id/);
  await assert.rejects(second, /without an id/);
  assert.equal(busy, false, 'the busy count is released');
  assert.equal(w.terminated, true, 'the worker that broke the protocol is retired');
});

test('a postMessage that throws releases its own busy count and rejects that compile', async () => {
  setCompileWorkerFactory(() => fakeWorker({ throwOnPost: true }));
  const p = compileWork('a', 'a.spectra', { quiet: true });
  await assert.rejects(p, /could not clone/);
  assert.equal(busy, false, 'the count the failed post took is given back');
});

test('a normal compile is busy until its reply settles it', async () => {
  const w = fakeWorker();
  setCompileWorkerFactory(() => w);
  const p = compileWork('a', 'a.spectra', { quiet: true });
  assert.equal(busy, true);
  assert.equal(w.posted.length, 1);
  w.onmessage({ data: { id: w.posted[0].id, ok: true } });
  assert.deepEqual(await p, { id: w.posted[0].id, ok: true });
  assert.equal(busy, false);
});
