// High vis replay: one on/off setting, default off. Mirrors colorblind.js:
//
//   * localStorage ('spectra:highvis') is the synchronous pre-paint cache
//     main.js applies before mount, so the persisted mode paints on frame one.
//   * the kvstore pref `highvis` (frontend-owned; Go never reads it) is the
//     source of truth: reconcileHighVis() re-reads it on boot and fixes any
//     drift. Never-set and corrupt values normalize to off.
// DATA-BOUNDARY-EXCEPTION-9 — Six pre-paint preferences keep a synchronous localStorage cache read before boot; the kvstore pref is the durable record; never view or navigation state; declared in PRODUCT.md data-boundary exceptions list (pre-paint prefs).
//
// "On" sets data-highvis="on" on <html>; "off" removes the attribute. The replay canvas
// reads the attribute once per frame (renderer.js readHighVisMode); the export window reads
// it when an export starts (the theme snapshot), so a running export keeps its choice.
import { getPref } from './services.js';

const KEY = 'spectra:highvis'; // localStorage cache: 'on' | 'off'
const PREF = 'highvis'; // kvstore key

// normalizeHighVis maps anything (missing, corrupt, wrong-typed) to a boolean.
export function normalizeHighVis(v) {
  return v === true;
}

// getHighVis reads the pre-paint cache; invalid/absent → off.
export function getHighVis() {
  try {
    return localStorage.getItem(KEY) === 'on';
  } catch {
    /* private mode / disabled storage — fall through to the default */
  }
  return false;
}

// applyHighVis sets or clears data-highvis on <html> and mirrors the value into the cache.
// Returns the normalized value actually applied.
export function applyHighVis(on) {
  const v = normalizeHighVis(on);
  if (v) document.documentElement.setAttribute('data-highvis', 'on');
  else document.documentElement.removeAttribute('data-highvis');
  try {
    localStorage.setItem(KEY, v ? 'on' : 'off');
  } catch {
    /* non-fatal — the attribute still applies for this session */
  }
  return v;
}

// reconcileHighVis re-reads the durable kvstore pref after boot and applies it when it
// differs from the cached value (the kvstore wins). Failures keep what painted.
export async function reconcileHighVis() {
  let stored;
  try {
    stored = await getPref(PREF);
  } catch {
    return getHighVis(); // bindings unavailable — keep what painted
  }
  const want = normalizeHighVis(stored);
  if (want !== getHighVis()) return applyHighVis(want);
  return want;
}
