// The start-up notice of a session that ended during heavy work (the Go
// side: heavymarker.go, AppService.CrashNotice). Loaded once per start;
// closing it keeps it closed for this run. Shown by CrashNotice.svelte,
// inside MapPackPrompt when that dialog is up, else at the top of the app.
import { getCrashNotice, dismissCrashNotice } from './services.js';

export const crashNotice = $state({ show: false, jobs: [], loaded: false });

// loadCrashNotice asks the backend once. A failed ask shows nothing.
export async function loadCrashNotice() {
  if (crashNotice.loaded) return;
  crashNotice.loaded = true;
  try {
    const n = await getCrashNotice();
    crashNotice.show = !!n?.show;
    crashNotice.jobs = Array.isArray(n?.jobs) ? n.jobs : [];
  } catch {
    crashNotice.show = false;
  }
}

// closeCrashNotice hides the notice here and tells the backend it is closed.
export function closeCrashNotice() {
  crashNotice.show = false;
  crashNotice.jobs = [];
  try {
    Promise.resolve(dismissCrashNotice()).catch(() => {});
  } catch {
    // The notice is closed here either way; the backend keeps no other copy to fix.
  }
}
