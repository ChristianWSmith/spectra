// Tests for exportprogress.js: the remaining-time estimate and the panel's text.
import { test } from 'node:test';
import assert from 'node:assert/strict';

const { estimateRemainingMs, progressFraction, writtenMb, formatDuration, remainingText, settingsText, ESTIMATE_MIN_FRAMES, fill } =
  await import('./exportprogress.js');
const { exportVideo: t } = await import('../strings/export.js');

test('the estimate is a placeholder (null) until enough frames have rendered', () => {
  const now = 100000;
  assert.equal(estimateRemainingMs({ startedAt: now - 5000, now, frame: 0, frameCount: 1800 }), null);
  assert.equal(estimateRemainingMs({ startedAt: now - 5000, now, frame: ESTIMATE_MIN_FRAMES - 1, frameCount: 1800 }), null);
  assert.equal(estimateRemainingMs({ startedAt: 0, now, frame: 50, frameCount: 1800 }), null, 'no start time');
  assert.equal(estimateRemainingMs({ startedAt: now - 5000, now, frame: 50, frameCount: 0 }), null, 'no frame count');
});

test('the estimate is elapsed per frame times the frames left', () => {
  const now = 100000;
  // 50 frames in 5 s: 100 ms a frame; 150 frames left: 15 s.
  assert.equal(estimateRemainingMs({ startedAt: now - 5000, now, frame: 50, frameCount: 200 }), 15000);
  // Done: nothing left.
  assert.equal(estimateRemainingMs({ startedAt: now - 5000, now, frame: 200, frameCount: 200 }), 0);
});

test('progress fraction is clamped and indeterminate without a total', () => {
  assert.equal(progressFraction({ frame: 0, frameCount: 0 }), null);
  assert.equal(progressFraction({ frame: 25, frameCount: 100 }), 0.25);
  assert.equal(progressFraction({ frame: 150, frameCount: 100 }), 1);
});

test('written size is shown in MiB to one decimal', () => {
  assert.equal(writtenMb(0), '0.0');
  assert.equal(writtenMb(-5), '0.0');
  assert.equal(writtenMb(1024 * 1024 * 3.456), '3.5');
});

test('durations read in seconds, minutes, then hours and minutes, rounded up', () => {
  assert.equal(formatDuration(1, t), '1 s');
  assert.equal(formatDuration(0, t), '1 s');
  assert.equal(formatDuration(45_000, t), '45 s');
  assert.equal(formatDuration(61_000, t), '2 min');
  assert.equal(formatDuration(3661_000, t), '1 h 2 min');
});

test('the remaining text is the placeholder until there is an estimate', () => {
  assert.equal(remainingText(null, t), t.jobRemainingEstimating);
  assert.equal(remainingText(120_000, t), '2 min left');
});

test('the settings line reads like 1920x1080 at 60 fps', () => {
  assert.equal(settingsText({ width: 1920, height: 1080 }, 60, t), '1920x1080 at 60 fps');
});

test('fill leaves unknown placeholders as written', () => {
  assert.equal(fill('a {x} b {y}', { x: 1 }), 'a 1 b {y}');
});

// The export window's panel and the main window's close trap read these strings: each
// must exist as a non-empty string (the strings audit checks the rest of the catalog).
test('the job, queued and exit strings the export UI reads exist and are not empty', () => {
  for (const key of ['jobRegionLabel', 'jobStarting', 'jobQueued', 'jobFinishing', 'jobCancelling', 'jobCancelled', 'jobDone', 'jobError', 'jobWritten', 'jobRemainingEstimating', 'analysisWaiting', 'exitTitle', 'exitMainMessage', 'exitExportMessage', 'exitConfirm', 'exitKeep']) {
    assert.equal(typeof t[key], 'string', `${key} is a string`);
    assert.ok(t[key].trim().length > 0, `${key} is not empty`);
  }
});
