// Spec formatters (DESIGN.md 7.9, IMPLEMENTATION Phase 1 item 3). These are the
// formats the Profile and Match views use. They are new and additive: the older
// formatters in fmt.js (fmtDuration, fmtMs, fmtClock) keep their current callers
// until Phases 3 and 4 move those surfaces to this module.
//
// A missing value renders as the dash (DASH, ruling 23). Zero is a real value
// here; the zero-as-dash rule (B13) belongs to fmtZeroDash and is not applied.

import { DASH } from './fmt.js';

const finite = (x) => typeof x === 'number' && Number.isFinite(x);

// thousands separates digits with commas: 12345 → "12,345".
function thousands(n) {
  return Math.round(n).toLocaleString('en-US');
}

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

/** perRound renders KPR, DPR and APR with two decimals. */
export function perRound(x) {
  return finite(x) ? x.toFixed(2) : DASH;
}

/** adr renders damage per round as an integer. */
export function adr(x) {
  return finite(x) ? String(Math.round(x)) : DASH;
}

/** ms renders a time as integer milliseconds: "412 ms". */
export function ms(x) {
  return finite(x) ? `${Math.round(x)} ms` : DASH;
}

/** angle renders degrees with one decimal and a degree sign: "12.3°". */
export function angle(deg) {
  return finite(deg) ? `${deg.toFixed(1)}°` : DASH;
}

/** money renders dollars with a thousands separator and no decimals: "$16,250". */
export function money(x) {
  return finite(x) ? `$${thousands(x)}` : DASH;
}

/** count renders an integer with a thousands separator. */
export function count(x) {
  return finite(x) ? thousands(x) : DASH;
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
 * duration renders a length of time as "m:ss" under an hour and "h:mm" from one
 * hour on (7.9). Seconds round to the nearest second.
 */
export function duration(seconds) {
  if (!finite(seconds) || seconds < 0) return DASH;
  const total = Math.round(seconds);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  if (h > 0) return `${h}:${String(m).padStart(2, '0')}`;
  const s = total % 60;
  return `${m}:${String(s).padStart(2, '0')}`;
}

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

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
