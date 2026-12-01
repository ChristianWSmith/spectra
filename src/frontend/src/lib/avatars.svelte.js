// Player profile pictures (internal/avatars): the manifest the Go side builds
// from the avatars dir, steam id → picture URL (GET /api/avatars/manifest.json).
// It loads on the first read and again on every library change (an import may
// have stored new pictures). Fail-soft: a missing manifest or entry is no
// picture, never an error.
import { onLibraryChanged } from './services.js';

let urls = $state({});
let started = false;

// refreshAvatars (re)reads the manifest. A failed read keeps the current map.
export function refreshAvatars() {
  return fetch('/api/avatars/manifest.json', { cache: 'no-store' })
    .then((r) => (r.ok ? r.json() : null))
    .then((m) => {
      urls = m && typeof m === 'object' ? m : {};
    })
    .catch(() => {});
}

// avatarUrl is the picture URL of one steam id, or null when none is stored.
export function avatarUrl(steam) {
  if (!started) {
    started = true;
    refreshAvatars();
    onLibraryChanged(() => refreshAvatars());
  }
  return urls[steam] ?? null;
}
