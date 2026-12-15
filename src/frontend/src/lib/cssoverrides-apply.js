// The DOM and kvstore side of the CSS overrides (pure rules live in
// cssoverrides.js). Storage follows the theme and font-size split:
//
//   * localStorage (CACHE_KEY) is the synchronous pre-paint cache. main.js calls
//     applyStoredOverrides() before mount, so the override paints on frame one.
//   * the kvstore pref css_overrides (PREF) is the durable record. It is written
//     debounced on every change, and reconcileOverrides() re-reads it after boot.
//     The kvstore wins: when it differs from the cache, its text is applied.
// DATA-BOUNDARY-EXCEPTION-9 — Five pre-paint preferences keep a synchronous localStorage cache read before boot; the kvstore pref is the durable record; never view or navigation state; declared in PRODUCT.md data-boundary exceptions list (pre-paint prefs).
//
// Every style and storage access is guarded. A malformed override never throws
// out of here; the browser drops the bad rules and the app keeps running.
import { getPref, setPref } from './services.js';
import { STYLE_ID, PREF, CACHE_KEY, normalizeOverrides } from './cssoverrides.js';

const PREVIEW_MS = 150; // live style update while typing
const SAVE_MS = 400; // kvstore write after the last change

export function getCachedOverrides() {
  try {
    return normalizeOverrides(localStorage.getItem(CACHE_KEY));
  } catch {
    return '';
  }
}

function cacheOverrides(text) {
  try {
    localStorage.setItem(CACHE_KEY, text);
  } catch {
    /* non-fatal: the style still applies for this session */
  }
}

// applyOverrideCSS writes the text into the <style id="spectra-overrides"> element,
// creating it in <head> on first use. Returns false (never throws) when the
// update fails.
export function applyOverrideCSS(text) {
  try {
    let el = document.getElementById(STYLE_ID);
    if (!el) {
      el = document.createElement('style');
      el.id = STYLE_ID;
      document.head.appendChild(el);
    }
    el.textContent = normalizeOverrides(text);
    return true;
  } catch {
    return false;
  }
}

// applyStoredOverrides is the pre-paint pass: the cached text, applied now.
export function applyStoredOverrides() {
  return applyOverrideCSS(getCachedOverrides());
}

// reconcileOverrides re-reads the kvstore pref after boot. When it differs from
// the cache, the stored text is applied and cached. Failures keep what is applied.
export async function reconcileOverrides() {
  let stored;
  try {
    stored = normalizeOverrides(await getPref(PREF));
  } catch {
    return getCachedOverrides(); // bindings unavailable: keep what painted
  }
  if (stored !== getCachedOverrides()) {
    cacheOverrides(stored);
    applyOverrideCSS(stored);
  }
  return stored;
}

// createOverrideSaver returns the debounced change handler for the editor.
// change(text) updates the cache at once, the style after PREVIEW_MS and the
// kvstore after SAVE_MS. flush() writes any pending save now (call it on unmount).
// onError receives the failure of a kvstore write.
export function createOverrideSaver(onError = () => {}) {
  let previewT = null;
  let saveT = null;
  let pending = null;
  const write = (text) => {
    saveT = null;
    pending = null;
    setPref(PREF, text).catch((e) => onError(e));
  };
  return {
    change(text) {
      cacheOverrides(text);
      clearTimeout(previewT);
      previewT = setTimeout(() => {
        previewT = null;
        applyOverrideCSS(text);
      }, PREVIEW_MS);
      clearTimeout(saveT);
      pending = text;
      saveT = setTimeout(() => write(text), SAVE_MS);
    },
    flush() {
      if (saveT === null) return;
      clearTimeout(previewT);
      previewT = null;
      clearTimeout(saveT);
      applyOverrideCSS(pending);
      write(pending);
    },
  };
}
