// The Profile's window-versus-baseline comparison (DESIGN 3.1, 3.2).
//
// The window and baseline values AND their difference are metrics: the Go live
// read (ProfileService.GetProfileScope) returns the window win rate, the
// baseline win rate and winRateDelta, which the statement computes in SQL
// (metrics.profileLiveWinRateDeltaSQL). This file only decides what to show and
// formats the returned numbers. It subtracts nothing.

/** The sample a baseline needs in the window before a delta is shown (DESIGN 3.1). */
export const BASELINE_MIN_MATCHES = 10;

/**
 * comparisonState says what a comparison cell can show.
 *   'none'  no baseline set (the scope chose 'none', or the read gave none)
 *   'thin'  the window has fewer than BASELINE_MIN_MATCHES matches: show the
 *           value and "no baseline yet", no delta
 *   'ok'    a delta can be shown (both rates present)
 * A rate with an empty denominator is missing, so its cell is 'none'.
 */
export function comparisonState(windowMatches, baseline, windowValue, baselineValue) {
  if (!baseline) return 'none';
  if (!Number.isFinite(windowValue) || !Number.isFinite(baselineValue)) return 'none';
  if (!Number.isFinite(windowMatches) || windowMatches < BASELINE_MIN_MATCHES) return 'thin';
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

/** deltaTone maps a returned metric difference to the favorable or unfavorable side, or '' for zero. */
export function deltaTone(delta) {
  if (!Number.isFinite(delta) || Math.round(delta * 100) === 0) return '';
  return delta > 0 ? 'good' : 'bad';
}
