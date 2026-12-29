// chartcolors.js: chart colours read from the CSS tokens on :root (XC-02). ECharts and the
// SVG charts' script-side colours cannot take a var(), so the chart code reads the computed
// token value. This is the plain (rune-free) half so the replay renderer and other node-loaded
// modules can import it; chartcolors.svelte.js wraps it with a reactive version for components.
// A theme switch changes data-theme on <html>, the colorblind setting changes data-colorblind, and
// the high vis setting changes data-highvis;
// the observer below bumps `version` and tells the listeners registered with onChartThemeChange.
let version = 0;
const listeners = new Set();

if (typeof document !== 'undefined' && typeof MutationObserver === 'function') {
  new MutationObserver(() => {
    version += 1;
    for (const fn of listeners) fn(version);
  }).observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme', 'data-colorblind', 'data-highvis'] });
}

// onChartThemeChange registers fn(version) to run on each theme switch; returns an unsubscribe.
export function onChartThemeChange(fn) {
  listeners.add(fn);
  return () => listeners.delete(fn);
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

// teamBarItemStyle is the ECharts itemStyle of one team's bars. Mode off (stripeColor null) it is
// the plain colour, exactly as before. With a stripe colour (the colourblind mode's team-b bars) it
// adds a decal: diagonal stripes in stripeColor over the team's colour. The decal is a pattern fill,
// which ECharts' SVG renderer draws too.
export function teamBarItemStyle(color, stripeColor = null) {
  if (!stripeColor) return { color };
  return {
    color,
    decal: {
      symbol: 'line',
      symbolSize: 1,
      rotation: Math.PI / 4,
      dashArrayX: [6, 4],
      dashArrayY: [6, 4],
      color: stripeColor,
      backgroundColor: color,
    },
  };
}
