// chartcolors.js: chart colours read from the CSS tokens on :root (XC-02). ECharts and the
// SVG charts' script-side colours cannot take a var(), so the chart code reads the computed
// token value. This is the plain (rune-free) half so the replay renderer and other node-loaded
// modules can import it; chartcolors.svelte.js wraps it with a reactive version for components.
// A theme switch changes data-theme on <html>, and the colorblind setting changes data-colorblind;
// the observer below bumps `version` and tells the listeners registered with onChartThemeChange.
let version = 0;
const listeners = new Set();

if (typeof document !== 'undefined' && typeof MutationObserver === 'function') {
  new MutationObserver(() => {
    version += 1;
    for (const fn of listeners) fn(version);
  }).observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme', 'data-colorblind'] });
}

// onChartThemeChange registers fn(version) to run on each theme switch; returns an unsubscribe.
export function onChartThemeChange(fn) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

// colorblindOn reports the colorblind setting as the canvas and charts read it: data-colorblind="on"
// on <html>. Callers that cache a result key it on this flag.
export function colorblindOn() {
  try {
    return document.documentElement.getAttribute('data-colorblind') === 'on';
  } catch {
    return false;
  }
}

// chartToken returns the computed value of one token (e.g. '--team-a'), or the fallback when
// the token is unset or no document exists. Callers that cache the result key it on data-theme.
export function chartToken(name, fallback = '') {
  try {
    const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
    return v || fallback;
  } catch {
    return fallback;
  }
}
