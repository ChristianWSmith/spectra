// libraryhealth.js — the boot-time library health check (store-free).
//
// App asks LibraryStatusService.GetLibraryHealth before it reads the
// library: a healthy library boots as before, a damaged one (the backend
// started degraded, see src/degraded.go) shows the corrupted-library panel
// and the boot issues no LibraryService call and schedules no warm pass.
// The decisions are pure so the node suite can drive them without Svelte.

import { LibraryStatusService } from '../../bindings/github.com/ChristianWSmith/spectra';

// The confirmation token ResetLibrary requires (degraded.go resetLibraryToken).
// The panel sends it only after the user confirms the reset dialog.
export const RESET_LIBRARY_TOKEN = 'RESET LIBRARY';

// checkLibraryHealth resolves the health snapshot. A failed check (an old
// binding set, a bridge error) is logged and treated as healthy, so a
// broken check never blocks a library that would open fine.
export async function checkLibraryHealth(fetchHealth = () => LibraryStatusService.GetLibraryHealth()) {
  try {
    return await fetchHealth();
  } catch (err) {
    console.warn('library health check failed; booting as healthy', err);
    return { ok: true, message: '', detail: '', canReset: false, restart: false, version: false };
  }
}

// shouldWarm: the warm passes and the boot library reads run only once the
// health check has answered healthy. null (not yet answered) is not healthy.
export function shouldWarm(health) {
  return health !== null && health !== undefined && health.ok === true;
}

// bootLibraryReads issues the Library route's first-paint reads, but only
// for a healthy library. reads.matches(query) and reads.jobs() are the
// service calls, passed in so the rule is testable without the bindings.
export function bootLibraryReads(health, route, reads) {
  if (!shouldWarm(health) || !route || route.name !== 'library') return false;
  const q = route.query || {};
  reads.matches({ map: String(q.map || ''), player: String(q.player || '') });
  reads.jobs();
  return true;
}

// resetLibrary moves the damaged files aside on the backend; it resolves
// with nothing on success and rejects with the backend's message otherwise.
export function resetLibrary(fetchReset = (t) => LibraryStatusService.ResetLibrary(t)) {
  return fetchReset(RESET_LIBRARY_TOKEN);
}
