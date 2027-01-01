// Formatting helpers for the M1 views. Pure functions — no services.
import * as S from './strings/index.js';
import { UTIL_DEFAULT_TICK_RATE } from './thresholds.generated.js';

// THE missing-value dash: the one glyph a missing value shows.
export const DASH = '\u2014';

// intoRoundSeconds is THE round-relative time arithmetic: seconds from
// the round's start tick to `tick` at the match rate — null when the
// round is unknown or the tick precedes its start (callers fall back to
// the match-relative clock, never a negative readout). Shared by
// chatClock below and roundClock, so the two clocks stay one rule.
export function intoRoundSeconds(tick, round, tickRate) {
  if (!round) return null;
  const into = tickSeconds(tick - round.startTick, tickRate);
  return into >= 0 ? into : null;
}

// chatClock renders a chat line's time cell: "RD12 1:23" — how far INTO
// its round the message was said, rendered with fmtClock. Messages with
// no containing round or with a negative offset fall back to a match-relative
// clock (tick / tickRate) — plain "m:ss", never a negative; keep it
// simple. The raw tick stays in the cell's title tooltip. This is THE
// chat clock: the round-relative clock a chat row's detail cell shows
// (Replay's selected-row detail, `selected.source === 'chat'`).
export function chatClock(c, roundByNumber, tickRate) {
  const r = (roundByNumber || new Map()).get(c.round);
  if (r) {
    const into = intoRoundSeconds(c.tick, r, tickRate);
    // Round prefix is spelled RD everywhere (owner: "standardize round
    // spelling everywhere as RD") — RD12, never R12.
    if (into != null) return `RD${r.number} ${fmtClock(into)}`;
  }
  return fmtClock(tickSeconds(c.tick, tickRate));
}

// chatTag renders the bracket tag of one chat message — the CHANNEL tag
// for all chat and the SIDE tag for team chat:
//
//   channel 'all'  → '[ALL]' — regardless of who spoke
//   channel 'team' → '[T]' or '[CT]' — the SPEAKER'S SIDE at that round:
//                    [T] = Terrorist, [CT] = Counter-Terrorist. A CT
//                    writing in team chat renders `name [CT]: message`.
//   system rows / an unknown channel, or a team-chat side that cannot be
//                    resolved → '' — NO bracket, never a guessed side.
//
// [T]/[CT] are the speaker's SIDE (Terrorist/CT), not "team" — shown only
// for team chat; all chat always reads [ALL]. This is THE chat tag every
// surface renders through (the DOM surfaces that link the name compose
// <ProfileLink> + chatTag + ': ' + text, so the link survives and the
// line reads identically).
export function chatTag(channel, side) {
  if (channel === 'all') return S.match.chatTagAll;
  if (channel === 'team') {
    const s = String(side || '').toLowerCase();
    if (s === 'ct') return S.match.chatTagCt;
    if (s === 't') return S.match.chatTagT;
  }
  return '';
}

// roundClock renders a tick as time INTO its round ("m:ss") — the
// round-relative row clock every per-round row shows (the Utility rows:
// how far into that round the throw happened). Same arithmetic and
// fallback as chatClock via intoRoundSeconds — an unknown round or a
// tick before its start renders the match-relative clock; the raw tick
// stays in the cell's title tooltip.
export function roundClock(tick, round, tickRate) {
  const into = intoRoundSeconds(tick, round, tickRate);
  return fmtClock(into != null ? into : tickSeconds(tick, tickRate));
}

// playClock renders a tick as time INTO the gameplay portion of its round
// ("m:ss"): seconds from the round's FREEZE END (freezeEndTick), so freeze
// time is excluded. A round with no usable freeze end (absent, or not past
// its start) has no gameplay clock, and a tick inside freeze time has no
// gameplay offset: both read the dash, never a guessed clock. The same
// freeze-end rule as the round duration (store roundRowSelect).
export function playClock(tick, round, tickRate) {
  const fe = round ? round.freezeEndTick : null;
  if (!Number.isFinite(fe) || !Number.isFinite(round.startTick) || fe <= round.startTick) return DASH;
  const into = tickSeconds(tick - fe, tickRate);
  return into >= 0 ? fmtClock(into) : DASH;
}

// fmtDuration renders seconds as "35m39s" (or "42s" / "1h02m03s").
export function fmtDuration(seconds) {
  if (!Number.isFinite(seconds) || seconds < 0) return DASH;
  const s = Math.round(seconds);
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  if (h > 0) return `${h}h${String(m).padStart(2, '0')}m${String(sec).padStart(2, '0')}s`;
  if (m > 0) return `${m}m${String(sec).padStart(2, '0')}s`;
  return `${sec}s`;
}

// fmtClock renders seconds as a clock position: "m:ss" ("0:45", "12:34")
// and "h:mm:ss" from one hour on ("1:02:03"). Rounds to the nearest
// second; non-finite or negative input renders "—". Unlike fmtDuration
// this is a *time of day* style readout, not a duration label.
export function fmtClock(seconds) {
  if (!Number.isFinite(seconds) || seconds < 0) return DASH;
  const s = Math.round(seconds);
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  if (h > 0) return `${h}:${String(m).padStart(2, '0')}:${String(sec).padStart(2, '0')}`;
  return `${m}:${String(sec).padStart(2, '0')}`;
}

// fmtMatchClock is fmtClock with a two-digit minute field in the m:ss
// shape ("02:05", "10:00"); the h:mm:ss shape is unchanged. Only the
// scrubber readout uses it: the owner's "R1 | MM:SS / MM:SS" format.
export function fmtMatchClock(seconds) {
  const s = fmtClock(seconds);
  return s.split(':').length === 2 && s.indexOf(':') === 1 ? `0${s}` : s;
}

// fmtRoundReadout — THE scrubber / mini-bar timer: "R1 | 02:05 / 31:40"
// (round at the playhead, then elapsed / total game time). The round
// prefix is omitted when no round is known (null, undefined, or a
// non-positive round number — the K/W labels are not round numbers).
export function fmtRoundReadout(roundNumber, elapsedSeconds, totalSeconds) {
  const clock = `${fmtMatchClock(elapsedSeconds)} / ${fmtMatchClock(totalSeconds)}`;
  const n = Number(roundNumber);
  return Number.isFinite(n) && n >= 1 ? `R${n} | ${clock}` : clock;
}

// parseClock — THE inverse of fmtClock (same file, same grammar): it
// accepts the clock shapes fmtClock renders — "m:ss" ("1:00", "1:05"),
// "h:mm:ss" from one hour on ("1:02:03") — plus what a user may TYPE
// into a clock field: zero-padded fields ("01:05") and the bare
// whole-seconds shorthand ("90"). It returns whole SECONDS. Anything
// else (empty, letters, a sign, a fractional or an over-range field
// such as "1:60" — fmtClock never emits one) is NaN: callers restore
// the value they displayed instead of writing NaN into state. Round-trip
// is the contract: fmtClock(parseClock(fmtClock(s))) === s for every
// whole second s ≥ 0 (unit-tested in fmt.test.js), which is what keeps a
// re-rendered time input from drifting while the user edits it.
export function parseClock(str) {
  if (typeof str !== 'string') return NaN;
  const s = str.trim();
  if (!s) return NaN;
  const parts = s.split(':');
  if (parts.length > 3) return NaN;
  const nums = parts.map((p) => (/^\d+$/.test(p) ? Number(p) : NaN));
  if (nums.some((n) => !Number.isFinite(n))) return NaN;
  if (parts.length === 1) return nums[0]; // bare seconds ("90")
  // Field ranges: the seconds (and the minutes of a h:mm:ss clock) are
  // 0–59 — a value outside them is not a clock fmtClock could have
  // produced ("1:60" is rejected, never silently folded to 2:00). The
  // leading m of "m:ss" and the bare seconds count are unbounded, so a
  // typed "75:30" still parses and re-displays canonically as "1:15:30".
  if (parts.length === 2) {
    const [m, sec] = nums;
    if (sec > 59) return NaN;
    return m * 60 + sec;
  }
  const [h, m, sec] = nums;
  if (m > 59 || sec > 59) return NaN;
  return h * 3600 + m * 60 + sec;
}

// tickSeconds converts demo ticks to seconds at the match tickrate. A missing or non-positive rate is NaN,
// which fmtClock renders as a dash: time is never shown at a guessed rate.
export function tickSeconds(ticks, tickRate) {
  const r = Number(tickRate);
  return r > 0 ? ticks / r : NaN;
}

// normTickRate normalizes a match tick rate: anything absent, non-numeric
// or <= 0 falls back to UTIL_DEFAULT_TICK_RATE (CS2's fixed simulation rate). The single home
// of the `> 0 ? : 64` rule — replay/engine.js (createEngine) and
// replay/audio.js call it.
export function normTickRate(tickRate) {
  return Number(tickRate) > 0 ? Number(tickRate) : UTIL_DEFAULT_TICK_RATE;
}

// fmtMoney renders a money amount in the signed, rounded, grouped style
// the Economy view canonicalised: "$1,234" and "−$1,234" (U+2212 minus,
// abs value grouped by the locale). Whole dollars only. A missing or
// non-numeric value is a dash, never $0.
export function fmtMoney(v) {
  const x = v == null || v === '' ? NaN : Number(v);
  if (!Number.isFinite(x)) return DASH;
  const n = Math.round(x);
  return (n < 0 ? '−$' : '$') + Math.abs(n).toLocaleString();
}

// fmtMetric renders one metric value for its format tag — the tag-driven
// formatter shared by the metric Builder's preview and the match
// scoreboard's pinned-metric columns (int | float1 | float2 | percent |
// currency, defaulting by integrality). float2 keeps a two-decimal tail
// unconditionally (Q6 — a whole-number K/D renders 2.00, never "2").
// PlayerProfile's trend formatter stays local for a different reason
// than a per-key shape: it takes the same format TAG, but a percent
// metric arrives ALREADY scaled (the series read serves 0..100), so it
// diverts percent to fmtPercent(v) and delegates every other tag here —
// fmtMetric's percent branch would multiply that value by 100 again.
//
// identity (the key-valued format, metrics expansion §3.3/§9): the
// value is a KEY, not a number — `key` is the stored value_key and
// `resolveName` maps it to the display name. Unresolved renders the
// dash: no key, no resolver, an empty name, or a resolver that falls
// back to the key itself (a raw SteamID64 is never display text —
// the user-domain text rule). The companion numeric value does not
// ride this function; the identity IS what it renders.
export function fmtMetric(v, format, key, resolveName) {
  if (format === 'identity') {
    const name = key && typeof resolveName === 'function' ? resolveName(key) : '';
    return name && name !== key ? name : DASH;
  }
  if (!Number.isFinite(v)) return DASH;
  switch (format) {
    case 'int':
      return fmtInt(v);
    case 'float1':
      return fmt1(v);
    case 'float2':
      return fmt2(v);
    case 'percent':
      return fmtPercent(v * 100);
    case 'currency':
      return fmtMoney(v);
    default:
      return Number.isInteger(v) ? fmtInt(v) : fmt2(v);
  }
}

// fmtMs renders a millisecond duration as seconds with one decimal
// ("1.5s") — flash durations in the utility panels and throw log.
export function fmtMs(ms) {
  const x = ms == null || ms === '' ? NaN : Number(ms);
  if (!Number.isFinite(x)) return DASH;
  return (x / 1000).toFixed(1) + 's';
}

// fmtZeroDash — THE zero → em-dash rule for the utility tables' value
// cells (product-owner rule): a value that counts NOTHING renders as the
// em dash "—"; a positive value renders as itself with an optional
// `unit` suffix ("42 dmg", "3 aff"). "Nothing" = 0 AND any missing /
// non-numeric input (null, undefined, NaN, '') — a cell with no measured
// value shows the dash, never a fabricated 0 (the unit goes with it: a
// dash never carries "dmg"). Deliberately OUT of scope, by the owner's
// carve-out: clock times (0:00 is a real time), the throw-log count
// (a 0 there is the table's N, not a value), identity fields (kind,
// thrower — and the coordinate cell's own both-zero rule lives in
// Utility.svelte) and the summary charts (charts, not tables — their bar
// tooltips render the raw value). Negative values render as themselves — never a dash; no
// cell produces one today (counts are ≥ 0).
export function fmtZeroDash(value, unit = '') {
  const n = Number(value);
  if (!Number.isFinite(n) || n === 0) return DASH;
  return unit ? `${n} ${unit}` : String(n);
}

// fmtBytes renders byte counts as MB (GB above 1024 MB).
export function fmtBytes(bytes) {
  if (!Number.isFinite(bytes) || bytes < 0) return DASH;
  const mb = bytes / (1024 * 1024);
  if (mb >= 1024) return `${(mb / 1024).toFixed(1)} GB`;
  if (mb >= 1) return `${mb.toFixed(1)} MB`;
  return `${(bytes / 1024).toFixed(1)} KB`;
}

// fmtPercent renders an already-0..100 value ("52%"). That is the scale
// every read-DTO percent field carries (KASTPct, DMGConvPct, the
// profile's WinPct/…): passing a 0..1 fraction here renders
// "0.05%" instead of "5%". The metric Builder's `percent` format tag is
// the deliberate exception — those values ARE 0..1 and fmtMetric scales
// them ×100 before calling this (never pass them raw).
// ringPres scales a value cell from the stored 0..1 fraction to the 0..100 scale a ring (RateRing,
// Donut) draws and formats. A percent metric's fraction given to a ring as it is shows 0.7% for a 70%
// rate, so every ring is fed through here. Any other cell (a dot, a failed read) is returned as it is.
export function ringPres(pres) {
  return pres.kind === 'value' ? { ...pres, value: pres.value * 100 } : pres;
}

export function fmtPercent(x) {
  if (!Number.isFinite(x)) return DASH;
  return `${round1(x)}%`;
}

// fmtDisplayValue formats a value already at display scale (a percent is 0..100, not a fraction) by its
// format tag: fmtPercent for a percent, else fmtMetric.
export function fmtDisplayValue(v, format) {
  return format === 'percent' ? fmtPercent(v) : fmtMetric(v, format);
}

// neverExtracted — THE "has this row ever extracted?" test: the Go zero
// time.Time behind a NULL matches.extracted_at, serialized as
// "0001-01-01T00:00:00Z" — what a queued/parsing/failed row carries
// until SaveExtracted stamps it (an absent/unparseable stamp reads the
// same: nothing was ever written). fmtDate renders its placeholder from
// this same predicate; the Library match rows gate their
// never-extracted presentation on it (queued-style "—" cells, the demo
// file name in Matchup, the one cancel control while queued/parsing).
export function neverExtracted(d) {
  if (d == null || d === '') return true;
  const date = d instanceof Date ? d : new Date(d);
  if (Number.isNaN(date.getTime())) return true;
  return date.getUTCFullYear() <= 1; // the Go zero time (never stamped)
}

// fmtDate renders a Date/ISO string as a locale date-time. A timestamp
// the backend never wrote (neverExtracted above) is "not extracted yet",
// not a date: it takes the placeholder instead of rendering a year-0001
// oddity on a still-parsing/queued/failed row.
export function fmtDate(d) {
  if (neverExtracted(d)) return DASH;
  const date = d instanceof Date ? d : new Date(d);
  return date.toLocaleString(undefined, {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

// fmtPatch renders the demo header's flattened CS2 PatchVersion
// (matches.patch_version — `x.y.z.w` from steam.inf with the dots
// stripped: 1.40.8.9 → 14089) back to its dotted form. THE canonical
// patch formatter — the match header's meta line and the profile trend
// dot tooltip both render through it.
//   5 digits (the CS2-era shape: x = 1 digit, y = 2, z/w = 1)
//     → dotted, split on that fixed width: 14089 → "1.40.8.9"
//   0  → "—" — unknown patch (the column default and the demo header's
//        absent optional field): NEVER rendered as "patch 0"
//   any other digit length (a component past its fixed width) → the raw
//        number as a string ("140101"): shown verbatim, never a version
//        fabricated from a shape this rule cannot decompose.
// Non-integer / missing input (null, undefined, NaN, negatives) is not a
// readable patch either → the placeholder.
export function fmtPatch(n) {
  if (!Number.isInteger(n) || n <= 0) return DASH;
  const s = String(n);
  if (s.length !== 5) return s;
  return `${s[0]}.${s.slice(1, 3)}.${s[3]}.${s[4]}`;
}

// round1 rounds a float to one decimal (the ±float formatter). A non-finite value is null, never 0.
export function round1(x) {
  if (!Number.isFinite(x)) return null;
  return Math.round(x * 10) / 10;
}

// fmt1 / fmt2 render floats with a fixed 1- / 2-decimal tail.
export function fmt1(x) {
  if (!Number.isFinite(x)) return DASH;
  return round1(x).toFixed(1);
}

export function fmt2(x) {
  if (!Number.isFinite(x)) return DASH;
  return (Math.round(x * 100) / 100).toFixed(2);
}

// fmtInt renders an integer with locale grouping.
export function fmtInt(x) {
  if (!Number.isFinite(x)) return DASH;
  return Math.round(x).toLocaleString();
}

// basename extracts the final path segment (Windows or POSIX separators).
export function basename(p) {
  if (!p) return '';
  const parts = String(p).split(/[\\/]/);
  return parts[parts.length - 1] || String(p);
}

// prettyJson pretty-prints a JSON string, falling back to the raw text.
export function prettyJson(s) {
  if (!s) return '';
  try {
    return JSON.stringify(JSON.parse(s), null, 2);
  } catch {
    return String(s);
  }
}

// plural picks the singular or plural form of a count's word: `one` for exactly 1,
// `many` otherwise (the empty string and "s" by default).
export function plural(n, one = '', many = 's') {
  return n === 1 ? one : many;
}

// signedFmt1 is a number to one decimal with its sign: + for a positive value, a minus sign (U+2212) for a
// negative one.
export function signedFmt1(v) {
  return (v > 0 ? '+' : v < 0 ? '−' : '') + fmt1(Math.abs(v));
}

// diffTone is the colour class of a signed value: favourable above zero, unfavourable below, neutral at
// zero or with no value.
export function diffTone(v) {
  return v > 0 ? 'cmp-good' : v < 0 ? 'cmp-bad' : '';
}

// directionTone is a signed value's colour by its metric's catalog direction (metrics.direction): a
// lower-is-better value flips its sign first, and a metric with no direction (or any other direction)
// carries no colour. The scoreboard's signed-cell rule, shared by the profile diff columns.
export function directionTone(direction, v) {
  if (direction !== 'higher' && direction !== 'lower') return '';
  return diffTone(direction === 'lower' ? -v : v);
}

// pairDiff is with minus without, or null when either side is missing.
export function pairDiff(withValue, withoutValue) {
  return withValue == null || withoutValue == null ? null : withValue - withoutValue;
}

// displayScale is a stored value at display scale: a percent is stored as a fraction and shown 0..100.
export function displayScale(v, format) {
  return format === 'percent' ? v * 100 : v;
}

// escapeHtml escapes the characters that break an HTML attribute or text node, as numeric entities.
const HTML_ESCAPES = { '&': '&#38;', '<': '&#60;', '>': '&#62;', '"': '&#34;', "'": '&#39;' };
export function escapeHtml(s) {
  return String(s).replace(/[&<>"']/g, (c) => HTML_ESCAPES[c]);
}
