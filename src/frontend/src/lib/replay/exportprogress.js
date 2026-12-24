// exportprogress — the export window's panel figures: the remaining-time estimate,
// the written size, the progress fraction and the settings line. Plain JS, no
// imports but the strings object the caller passes in, so node --test drives it.

// The estimate needs this many rendered frames: the first frames are not the rate.
export const ESTIMATE_MIN_FRAMES = 10;

// fill(template, vars) — replaces {name} placeholders. Unknown names stay as written.
export function fill(template, vars) {
  return String(template).replace(/\{(\w+)\}/g, (m, k) => (Object.prototype.hasOwnProperty.call(vars, k) ? String(vars[k]) : m));
}

// estimateRemainingMs({ startedAt, now, frame, frameCount }) — the time left, in ms,
// from the elapsed time and the fraction done: elapsed / frame * frames left. null
// while there is not enough progress to say (no start, no frame count, or fewer than
// ESTIMATE_MIN_FRAMES frames): the panel shows a placeholder then. 0 once all frames are done.
export function estimateRemainingMs({ startedAt = 0, now = Date.now(), frame = 0, frameCount = 0 } = {}) {
  if (!(startedAt > 0) || !(frameCount > 0) || frame < ESTIMATE_MIN_FRAMES) return null;
  const elapsed = now - startedAt;
  if (!(elapsed > 0)) return null;
  const left = Math.max(0, frameCount - frame);
  return Math.round((elapsed / frame) * left);
}

// progressFraction({ frame, frameCount }) — 0 to 1, or null when the total is not known
// (the bar is then indeterminate).
export function progressFraction({ frame = 0, frameCount = 0 } = {}) {
  if (!(frameCount > 0)) return null;
  return Math.min(1, Math.max(0, frame / frameCount));
}

// writtenMb(bytes) — the written size in MiB to one decimal, as the panel shows it.
export function writtenMb(bytes) {
  return ((bytes > 0 ? bytes : 0) / (1024 * 1024)).toFixed(1);
}

// formatDuration(ms, t) — "45 s", "3 min", "1 h 5 min", from the export strings t.
// Rounds up, so a non-zero time never reads as 0.
export function formatDuration(ms, t) {
  const total = Math.max(1, Math.ceil(Math.max(0, ms) / 1000));
  if (total < 60) return fill(t.durationSeconds, { n: total });
  if (total < 3600) return fill(t.durationMinutes, { n: Math.ceil(total / 60) });
  const h = Math.floor(total / 3600);
  const m = Math.ceil((total % 3600) / 60);
  return fill(t.durationHoursMinutes, { h, m });
}

// remainingText(ms, t) — the panel's remaining-time text: "2 min left", or the
// placeholder while the estimate is null.
export function remainingText(ms, t) {
  if (ms === null || ms === undefined) return t.jobRemainingEstimating;
  return fill(t.jobRemaining, { time: formatDuration(ms, t) });
}

// settingsText(settings, size, t) — "1920x1080 at 60 fps" from the export settings'
// pixel size ({width, height}) and fps.
export function settingsText(size, fps, t) {
  return fill(t.jobFormat, { width: size.width, height: size.height, fps });
}
