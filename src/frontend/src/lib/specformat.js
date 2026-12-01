// Spec formatters (DESIGN.md 7.9): the Profile and Match formats that fmt.js does
// not already render. money, count, adr, ms and duration are not here: their
// names are exported from helperdefs.js as the fmt.js functions (fmtMoney, fmtInt,
// fmtClock, fmtMs), which own those formats.
//
// A missing value renders as the dash (DASH, ruling 23). Zero is a real value
// here; the zero-as-dash rule (B13) belongs to fmtZeroDash and is not applied.

import { DASH } from './fmt.js';

const finite = (x) => typeof x === 'number' && Number.isFinite(x);

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/**
 * rate renders a 0..1 fraction as an integer percent. One decimal below a
 * denominator of 20 (B14, 7.9). The denominator itself is not displayed (A2);
 * the caller passes it only to choose the precision.
 */
export function rate(fraction, denominator) {
  if (!finite(fraction)) return DASH;
  const pct = fraction * 100;
  if (finite(denominator) && denominator < 20) return `${pct.toFixed(1)}%`;
  return `${Math.round(pct)}%`;
}

/** ratio renders K/D with two decimals. */
export function ratio(x) {
  return finite(x) ? x.toFixed(2) : DASH;
}

/** perRound renders KPR, DPR and APR with two decimals (the same rule as ratio). */
export const perRound = ratio;

/** angle renders degrees with one decimal and a degree sign: "12.3°". */
export function angle(deg) {
  return finite(deg) ? `${deg.toFixed(1)}°` : DASH;
}

/**
 * delta renders a signed change in the metric's own unit. unit is appended
 * as written (for example "pp", "%", "" ). Zero carries no sign.
 */
export function delta(x, unit = '') {
  if (!finite(x)) return DASH;
  const body = Math.abs(x).toFixed(Number.isInteger(x) ? 0 : 1);
  const sign = x > 0 ? '+' : x < 0 ? '−' : '';
  return `${sign}${body}${unit}`;
}

/**
 * date renders a timestamp as "2 d ago" under seven days and "26 Nov" otherwise
 * (7.9). now is injected so the output is deterministic under test.
 */
export function date(value, now = new Date()) {
  const d = value instanceof Date ? value : new Date(value);
  if (Number.isNaN(d.getTime())) return DASH;
  const ageMs = now.getTime() - d.getTime();
  const days = Math.floor(ageMs / 86400000);
  if (ageMs >= 0 && days < 7) return `${days} d ago`;
  return `${d.getDate()} ${MONTHS[d.getMonth()]}`;
}
