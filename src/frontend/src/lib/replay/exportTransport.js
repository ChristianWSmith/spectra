// exportTransport — the real transport for exportDriver.js.
//
// Session control goes through services.js (startExport, finishExport,
// cancelExport: the ExportService bindings). The MP4 bytes do not cross the bindings: each
// chunk is a raw POST to /api/export/session/<id>/chunk?index=N (the Go route
// handleExportChunk). The driver calls start() once, chunk() in index order,
// then finish() or cancel().
//
// Kept apart from exportDriver.js so the driver stays testable without the
// bindings. A failed chunk POST throws with the server's message; the driver
// then cancels the session.

import { startExport, finishExport, cancelExport } from '../services.js';

// The live session-control calls, reached through services.js (the backend's only gateway).
const liveBindings = {
  StartExport: (dest, jobId) => startExport(dest, jobId),
  FinishExport: (id, dest) => finishExport(id, dest),
  CancelExport: (id) => cancelExport(id),
};

export function createExportTransport({ fetchImpl = globalThis.fetch, bindings = liveBindings } = {}) {
  return {
    start(dest, jobId = '') {
      return bindings.StartExport(dest, jobId);
    },

    async chunk(id, index, bytes) {
      const url = `/api/export/session/${encodeURIComponent(id)}/chunk?index=${index}`;
      const res = await fetchImpl(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/octet-stream' },
        body: bytes,
      });
      if (!res.ok) {
        const msg = (await res.text().catch(() => '')).trim();
        throw new Error(`export chunk ${index} rejected (${res.status}): ${msg || res.statusText}`);
      }
    },

    finish(id, dest) {
      return bindings.FinishExport(id, dest);
    },

    cancel(id) {
      return bindings.CancelExport(id);
    },
  };
}
