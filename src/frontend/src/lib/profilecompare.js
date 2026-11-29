// The Profile's window-versus-baseline comparison (DESIGN 3.1, 3.2).
//
// The window and baseline values AND their difference are metrics: the Go live
// read (ProfileService.GetProfileScope) returns the window win rate, the
// baseline win rate and winRateDelta, which the statement computes in SQL
// (metrics.profileLiveWinRateDeltaSQL). This file only decides what to show and
// formats the returned numbers. It subtracts nothing.

import { fill } from './strings/index.js';

/**
 * comparisonState says what a comparison cell can show.
 *   'none'  no comparison set: no baseline (the scope chose 'none', or the read
 *           gave none), or the window has no matches
 *   'ok'    a delta can be shown (both rates present, the window has matches)
 * A rate with an empty denominator is missing, so its cell is 'none'.
 */
export function comparisonState(windowMatches, baseline, windowValue, baselineValue) {
  if (!baseline) return 'none';
  if (!Number.isFinite(windowValue) || !Number.isFinite(baselineValue)) return 'none';
  if (!Number.isFinite(windowMatches) || windowMatches <= 0) return 'none';
  return 'ok';
}

/**
 * formatRatePoints renders a metric fraction difference, as returned by the
 * server, as signed percentage points with the caller's unit text (the
 * catalog's "pts"): "+6 pts", "-3 pts", and "0" for zero (DESIGN 3.2). Rounds
 * to whole points; a difference that rounds to zero shows "0" with no unit.
 * Returns '' for a missing (null) value.
 */
export function formatRatePoints(delta, unit) {
  if (!Number.isFinite(delta)) return '';
  const pts = Math.round(delta * 100);
  if (pts === 0) return '0';
  return `${pts > 0 ? '+' : '-'}${Math.abs(pts)} ${unit}`;
}

/**
 * deltaTone maps a returned metric difference to the favorable or unfavorable
 * side, or '' for zero. `better` is the cell's declared direction ('higher' or
 * 'lower', from the catalog): a rise is favorable when the cell is higher-is-
 * better. Zero, at the cell's display precision (scale: 100 for two decimals and
 * for points), has no tone.
 */
export function deltaTone(delta, better = 'higher', scale = 100) {
  if (!Number.isFinite(delta) || Math.round(delta * scale) === 0) return '';
  const up = delta > 0;
  return up === (better !== 'lower') ? 'good' : 'bad';
}

/** displayScale is the rounding scale a format shows: one decimal is 10, two decimals or points are 100. */
export function displayScale(format) {
  if (format === 'int') return 1;
  if (format === 'float1') return 10;
  return 100;
}

/**
 * formatCellDelta renders a cell's returned difference with the cell's own
 * format: a percent cell as signed points (formatRatePoints, with the catalog's
 * unit), any other as a signed value in the metric's own decimals (fmt renders
 * the magnitude). '' for a missing (null) value.
 */
export function formatCellDelta(delta, format, unit, fmt) {
  if (!Number.isFinite(delta)) return '';
  if (format === 'percent') return formatRatePoints(delta, unit);
  const magnitude = fmt(Math.abs(delta));
  if (magnitude === fmt(0)) return magnitude;
  return `${delta > 0 ? '+' : '-'}${magnitude}`;
}

/**
 * baselineBasis names the comparison set in words, from the scope's baseline and
 * window size, with the catalog's strings (S is the profiles catalog).
 */
export function baselineBasis(baseline, windowN, S) {
  if (baseline === 'all_other') return S.compareBasisOwn;
  if (baseline === 'same_map') return S.compareBasisSameMap;
  if (baseline === 'previous') return fill(S.compareBasisPrevious, { n: windowN });
  return S.compareNoSet;
}
