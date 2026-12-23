// exportTransport — the real transport for exportDriver.js: chunks are raw POSTs to
// /api/export/session/<id>/chunk?index=N, session control goes through the
// ExportService bindings. fetch and the bindings are fakes; nothing hits the network.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';

// exportTransport imports services.js, which pulls in the generated bindings and the
// Wails runtime, neither of which exists in a checkout that has never been built. The
// hook points that import at an inline module exporting the three export session calls;
// every call the tests make goes through the injected `bindings` object anyway.
const SERVICES_STUB = `data:text/javascript,${encodeURIComponent(
  'export function startExport() {} export function finishExport() {} export function cancelExport() {}',
)}`;
registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier.endsWith('services.js')) return { url: SERVICES_STUB, shortCircuit: true };
    return nextResolve(specifier, context);
  },
});

const { createExportTransport } = await import('./exportTransport.js');

// A fake fetch that records each request and answers with the given response.
function recordingFetch(respond = () => ({ ok: true, status: 204, statusText: 'No Content' })) {
  const calls = [];
  const fetchImpl = async (url, init) => {
    calls.push({ url, init });
    return respond(url, init);
  };
  return { calls, fetchImpl };
}

// A fake of the Go session's Append rule (session.go: index != s.next is
// ErrOutOfOrder, mapped to 409 by exportChunkStatus in exportservice.go).
function goLikeFetch() {
  let next = 0;
  return recordingFetch((url) => {
    const index = Number(new URL(url, 'http://local').searchParams.get('index'));
    if (index !== next) {
      return {
        ok: false,
        status: 409,
        statusText: 'Conflict',
        text: async () => `export: chunk out of order: want ${next}, got ${index}`,
      };
    }
    next += 1;
    return { ok: true, status: 204, statusText: 'No Content' };
  });
}

test('a chunk is posted to its session URL with the index as a query and the raw bytes as the body', async () => {
  const { calls, fetchImpl } = recordingFetch();
  const t = createExportTransport({ fetchImpl, bindings: {} });
  const bytes = new Uint8Array([9, 8, 7]);
  await t.chunk('sess-7', 3, bytes);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].url, '/api/export/session/sess-7/chunk?index=3');
  assert.equal(calls[0].init.method, 'POST');
  assert.equal(calls[0].init.headers['Content-Type'], 'application/octet-stream');
  assert.equal(calls[0].init.body, bytes, 'the body is the chunk itself, not a copy or a string');
  // Must-fail: if the index were dropped from the query, or the body were JSON-encoded,
  // the URL or body assertions above would fail.
});

test('the session id is URL-encoded in the chunk path', async () => {
  const { calls, fetchImpl } = recordingFetch();
  const t = createExportTransport({ fetchImpl, bindings: {} });
  await t.chunk('a b/c?d', 0, new Uint8Array(1));
  assert.equal(calls[0].url, '/api/export/session/a%20b%2Fc%3Fd/chunk?index=0');
  // Must-fail: if the id were interpolated raw, a slash in it would route the chunk
  // to another path and this URL check would fail.
});

test('a non-2xx chunk response rejects with the status and the server message', async () => {
  const { fetchImpl } = recordingFetch(() => ({
    ok: false,
    status: 413,
    statusText: 'Payload Too Large',
    text: async () => 'export: chunk too large\n',
  }));
  const t = createExportTransport({ fetchImpl, bindings: {} });
  await assert.rejects(t.chunk('s', 2, new Uint8Array(1)), (err) => {
    assert.ok(err instanceof Error);
    assert.equal(err.message, 'export chunk 2 rejected (413): export: chunk too large');
    return true;
  });
  // Must-fail: if the !res.ok check were removed, chunk would resolve, the driver would
  // carry on with the next index, and this rejection would never happen.
});

test('a failed response with an empty or unreadable body still rejects, using the status text', async () => {
  for (const text of [async () => '', async () => Promise.reject(new Error('socket closed'))]) {
    const { fetchImpl } = recordingFetch(() => ({
      ok: false,
      status: 500,
      statusText: 'Internal Server Error',
      text,
    }));
    const t = createExportTransport({ fetchImpl, bindings: {} });
    await assert.rejects(t.chunk('s', 0, new Uint8Array(1)), /export chunk 0 rejected \(500\): Internal Server Error/);
  }
});

test('chunks posted out of order: the transport posts them as given, and the server rejects the skipped index', async () => {
  // The transport does not check ordering itself: the driver (exportDriver.js
  // sendPending) posts indexes in order, and the Go session enforces it
  // (ErrOutOfOrder in src/internal/exportsession/session.go, Append: index != s.next,
  // mapped to 409 by exportChunkStatus). This test pins that split: the client sends
  // index 2 without complaint and the rejection comes back from the server's 409.
  const { calls, fetchImpl } = goLikeFetch();
  const t = createExportTransport({ fetchImpl, bindings: {} });
  await t.chunk('s', 0, new Uint8Array([1]));
  await assert.rejects(
    t.chunk('s', 2, new Uint8Array([3])),
    /export chunk 2 rejected \(409\): export: chunk out of order: want 1, got 2/,
  );
  assert.deepEqual(
    calls.map((c) => new URL(c.url, 'http://local').searchParams.get('index')),
    ['0', '2'],
    'the skipped index went to the server; the transport did not filter it',
  );
  // Must-fail: if the transport swallowed a rejected POST (catch and return), the
  // skipped index would go unnoticed and the rejects assertion would fail.
});

test('a repeated index is also rejected by the server, and the transport surfaces it', async () => {
  const { fetchImpl } = goLikeFetch();
  const t = createExportTransport({ fetchImpl, bindings: {} });
  await t.chunk('s', 0, new Uint8Array([1]));
  await assert.rejects(t.chunk('s', 0, new Uint8Array([1])), /rejected \(409\): export: chunk out of order: want 1, got 0/);
  // Must-fail: the same swallow-the-error break as above would let a duplicate chunk
  // corrupt the file silently.
});

test('start, finish and cancel go through the bindings with the session id and destination', async () => {
  const seen = [];
  const bindings = {
    StartExport: (dest) => {
      seen.push(['start', dest]);
      return 'sess-9';
    },
    FinishExport: (id, dest) => {
      seen.push(['finish', id, dest]);
      return { path: dest };
    },
    CancelExport: (id) => {
      seen.push(['cancel', id]);
    },
  };
  const t = createExportTransport({ fetchImpl: recordingFetch().fetchImpl, bindings });
  assert.equal(await t.start('/out/x.mp4'), 'sess-9');
  assert.deepEqual(await t.finish('sess-9', '/out/x.mp4'), { path: '/out/x.mp4' });
  await t.cancel('sess-9');
  assert.deepEqual(seen, [['start', '/out/x.mp4'], ['finish', 'sess-9', '/out/x.mp4'], ['cancel', 'sess-9']]);
  // Must-fail: if finish dropped the destination, or cancel posted to the wrong
  // session, the seen-calls assertion would fail.
});
