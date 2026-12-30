// utilitystill.js: the Utility library's Render tab reads one first-person still of a pinned throw
// (GET /api/utility-still/<map>?x=&y=&z=&yaw=&pitch=&eye=, a 1280x720 PNG). The pin row carries
// pos [x, y, z] (the throw's feet origin), ang [pitch, yaw] (degrees, pitch positive = looking down)
// and eyeZ, the eye height the demo recorded at the throw. A pin without an eye height has no still:
// the route needs the eye, and nothing is guessed. The query builders and the row parse are pure;
// the fetch takes an AbortSignal.

// pinEye: the pin's recorded eye height when it is a finite number above zero; null otherwise.
export function pinEye(pin) {
  const e = pin && pin.eyeZ;
  return typeof e === 'number' && Number.isFinite(e) && e > 0 ? e : null;
}

// stillQuery: the query string for a pin row, or null when the pin records no eye height.
export function stillQuery(pin) {
  const eye = pinEye(pin);
  if (eye === null) return null;
  const pos = pin.pos || [];
  const ang = pin.ang || [];
  return new URLSearchParams({
    x: String(pos[0]),
    y: String(pos[1]),
    z: String(pos[2]),
    yaw: String(ang[1]),
    pitch: String(ang[0]),
    eye: String(eye),
  }).toString();
}

// stillUrl: the route path for a pin row, its map as the path segment; null without an eye height.
export function stillUrl(pin) {
  const query = stillQuery(pin);
  if (query === null) return null;
  return `/api/utility-still/${encodeURIComponent(pin.map)}?${query}`;
}

// fetchUtilityStill: { url, blob, textured } for a pin row. url is an object URL the caller owns (revoke
// it); blob is the same PNG bytes, kept for the native save (an anchor download is silent in the desktop
// webview). textured is false when the server drew the untextured fallback (no CS2 install). Throws on a
// non-OK status or an abort; an aborted call never creates an object URL.
export async function fetchUtilityStill(pin, signal) {
  const url = stillUrl(pin);
  if (url === null) throw new Error('utility still: no eye height recorded for this throw');
  const res = await fetch(url, { signal });
  if (!res.ok) throw new Error(`utility still: HTTP ${res.status}`);
  const blob = await res.blob();
  if (signal && signal.aborted) throw Object.assign(new Error('aborted'), { name: 'AbortError' });
  return {
    url: URL.createObjectURL(blob),
    blob,
    textured: res.headers.get('X-Utility-Still-Textured') !== 'false',
  };
}
