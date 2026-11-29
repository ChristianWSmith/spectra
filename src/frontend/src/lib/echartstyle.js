// House style for every ECharts chart (DESIGN.md 7.7; IMPLEMENTATION Q10, Phase 1 item 5).
// Pure JS so the rules are testable without a DOM. EChart.svelte applies it.
//
// Rules applied here:
//   - gridlines horizontal only, 1 px (vertical rules are added per chart, not here)
//   - legend at the top right, one line
//   - charts animate once on first view (300 ms); no animation on updates
//   - accessible: ECharts' own aria support on, the text summary is set by the caller
//   - four to six axis ticks (splitNumber 5)

export const FIRST_VIEW_ANIMATION_MS = 300;

/**
 * prefersReducedMotion reports the viewer's reduced-motion setting (DESIGN 11).
 * False when there is no window or matchMedia (tests, server).
 */
export function prefersReducedMotion(win = globalThis) {
  try {
    return typeof win.matchMedia === 'function' && win.matchMedia('(prefers-reduced-motion: reduce)').matches;
  } catch {
    return false;
  }
}

/**
 * withHouseStyle merges the house defaults under a chart's own option. The
 * caller's values win, except where a rule is absolute (no update animation,
 * and no entrance animation for a reduced-motion viewer).
 */
export function withHouseStyle(option = {}, { reducedMotion = false } = {}) {
  const yAxes = Array.isArray(option.yAxis) ? option.yAxis : [option.yAxis || {}];
  return {
    animation: true,
    animationDuration: FIRST_VIEW_ANIMATION_MS,
    animationDurationUpdate: 0,
    aria: { enabled: true },
    ...option,
    ...(reducedMotion ? { animation: false, animationDuration: 0 } : {}),
    legend: {
      top: 0,
      right: 0,
      orient: 'horizontal',
      ...(option.legend || {}),
    },
    yAxis: yAxes.map((axis) => ({
      splitNumber: 5,
      splitLine: { show: true, lineStyle: { width: 1 } },
      ...axis,
    })),
    xAxis: (Array.isArray(option.xAxis) ? option.xAxis : [option.xAxis || {}]).map((axis) => ({
      splitLine: { show: false },
      ...axis,
    })),
  };
}
