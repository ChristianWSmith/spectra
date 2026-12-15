// Colorblind mode: one on/off setting, default off. Mirrors fontsize.js:
//
//   * localStorage ('spectra:colorblind') is the synchronous pre-paint cache
//     main.js applies before mount, so the persisted mode paints on frame one.
//   * the kvstore pref `colorblind` (frontend-owned; Go never reads it) is the
//     source of truth: reconcileColorblind() re-reads it on boot and fixes any
//     drift. Never-set and corrupt values normalize to off.
// DATA-BOUNDARY-EXCEPTION-9 — Five pre-paint preferences keep a synchronous localStorage cache read before boot; the kvstore pref is the durable record; never view or navigation state; declared in PRODUCT.md data-boundary exceptions list (pre-paint prefs).
//
// "On" sets data-colorblind="on" on <html>; "off" removes the attribute. The
// colour swap itself is CSS (public/style-m3b.css, the :root[data-colorblind="on"]
// blocks), and the replay canvas re-reads its tones on the attribute change.
import { getPref } from './services.js';

const KEY = 'spectra:colorblind'; // localStorage cache: 'on' | 'off'
const PREF = 'colorblind'; // kvstore key

// normalizeColorblind maps anything (missing, corrupt, wrong-typed) to a boolean.
export function normalizeColorblind(v) {
  return v === true;
}

// getColorblind reads the pre-paint cache; invalid/absent → off.
export function getColorblind() {
  try {
    return localStorage.getItem(KEY) === 'on';
  } catch {
    /* private mode / disabled storage — fall through to the default */
  }
  return false;
}

// applyColorblind sets or clears data-colorblind on <html> and mirrors the value into the
// cache. Returns the normalized value actually applied.
export function applyColorblind(on) {
  const v = normalizeColorblind(on);
  if (v) document.documentElement.setAttribute('data-colorblind', 'on');
  else document.documentElement.removeAttribute('data-colorblind');
  try {
    localStorage.setItem(KEY, v ? 'on' : 'off');
  } catch {
    /* non-fatal — the attribute still applies for this session */
  }
  return v;
}

// reconcileColorblind re-reads the durable kvstore pref after boot and applies it when it
// differs from the cached value (the kvstore wins). Failures keep what painted.
export async function reconcileColorblind() {
  let stored;
  try {
    stored = await getPref(PREF);
  } catch {
    return getColorblind(); // bindings unavailable — keep what painted
  }
  const want = normalizeColorblind(stored);
  if (want !== getColorblind()) return applyColorblind(want);
  return want;
}
