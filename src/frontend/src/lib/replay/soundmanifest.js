// THE sound-manifest memo (GET /api/sounds/manifest.json). Lives apart from
// sfx.js so the session-wide decoded-sound bank (soundbank.js) can read the
// manifest without importing the engine (no import cycle). sfx.js re-exports
// these names, so existing importers keep their path.
// The fail-soft empty manifest — frozen so callers can share it safely.
const EMPTY_MANIFEST = Object.freeze({
  extracted: false,
  count: 0,
  sounds: Object.freeze({}),
  note: '',
});

// Session memo: one fetch per page load; resetSoundManifest() drops it
// (call it after a successful SoundService.ExtractSounds). Mirrors
// icons.js's loadIconManifest.
let manifestPromise = null;

// normalizeManifest is the fail-soft boundary: any input (null, a 404
// body, a malformed payload) becomes a well-formed manifest with the same
// three keys, so callers never shape-check. Only string→string[] entries
// survive; count is recomputed so count === sounds size.
export function normalizeSoundManifest(raw) {
  if (raw == null || typeof raw !== 'object') return EMPTY_MANIFEST;
  const sounds = {};
  if (raw.sounds != null && typeof raw.sounds === 'object') {
    for (const [name, urls] of Object.entries(raw.sounds)) {
      if (typeof name !== 'string' || !Array.isArray(urls)) continue;
      const list = urls.filter((u) => typeof u === 'string' && u !== '');
      if (list.length > 0) sounds[name] = list;
    }
  }
  if (Object.keys(sounds).length === 0) return EMPTY_MANIFEST;
  return Object.freeze({
    extracted: raw.extracted !== false,
    count: Object.keys(sounds).length,
    sounds: Object.freeze(sounds),
    note: typeof raw.note === 'string' ? raw.note : '',
  });
}

// loadSoundManifest fetches /api/sounds/manifest.json once per session.
// Resolves to a normalized manifest on every path: 404/network failure →
// the empty manifest (extracted:false) — the caller then skips sound
// playback entirely. Failures are NOT memoized (the next call retries);
// a successful body stays memoized until resetSoundManifest().
export function loadSoundManifest() {
  if (!manifestPromise) {
    const p = fetch('/api/sounds/manifest.json', { cache: 'no-store' })
      .then((res) =>
        res && res.ok
          ? res.json().then(normalizeSoundManifest)
          : Promise.reject(new Error('sound manifest unavailable')),
      )
      .catch(() => {
        // Fail-soft for THIS caller (resolves to the empty manifest) but
        // re-arm the memo so the next call refetches — re-arm only if
        // the memo still points at us (resetSoundManifest may have won).
        if (manifestPromise === p) manifestPromise = null;
        return EMPTY_MANIFEST;
      });
    manifestPromise = p;
  }
  return manifestPromise;
}

// resetSoundManifest drops the session memo so the next
// loadSoundManifest refetches — call it after SoundService.ExtractSounds
// succeeds.
export function resetSoundManifest() {
  manifestPromise = null;
}
