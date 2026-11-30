// chartcolors.svelte.js: chart colours read from the CSS tokens on :root (XC-02). ECharts
// and the SVG charts' script-side colours cannot take a var(), so the chart code reads the
// computed token value. A theme switch changes data-theme on <html>; the observer below bumps
// `version`, and a derivation that called chartToken re-runs with the new palette.
let version = $state(0);

if (typeof document !== 'undefined' && typeof MutationObserver === 'function') {
  new MutationObserver(() => {
    version += 1;
  }).observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
}

// chartToken returns the computed value of one token (e.g. '--team-a'), or the fallback when
// the token is unset or no document exists. Call it inside a $derived so a theme switch re-reads.
export function chartToken(name, fallback = '') {
  void version;
  try {
    const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
    return v || fallback;
  } catch {
    return fallback;
  }
}
