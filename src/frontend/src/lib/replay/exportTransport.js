// exportTransport — the real transport for exportDriver.js.
//
// Session control goes through the ExportService bindings (StartExport,
// FinishExport, CancelExport). The MP4 bytes do not cross the bindings: each
// chunk is a raw POST to /api/export/session/<id>/chunk?index=N (the Go route
// handleExportChunk). The driver calls start() once, chunk() in index order,
// then finish() or cancel().
//
// Kept apart from exportDriver.js so the driver stays testable without the
// bindings. A failed chunk POST throws with the server's message; the driver
// then cancels the session.

import { ExportService } from '../../../bindings/github.com/ChristianWSmith/spectra';

// The live bindings, called through the ExportService namespace like every
// other service (services.js), so the deadscan sees these calls as frontend callers.
const liveBindings = {
  StartExport: (dest) => ExportService.StartExport(dest),
  FinishExport: (id, dest) => ExportService.FinishExport(id, dest),
  CancelExport: (id) => ExportService.CancelExport(id),
};

export function createExportTransport({ fetchImpl = globalThis.fetch, bindings = liveBindings } = {}) {
  return {
    start(dest) {
      return bindings.StartExport(dest);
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
