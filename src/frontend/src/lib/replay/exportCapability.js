// exportCapability — what this web view can encode for "Export video", asked once
// per opening of the export window (and again only when the bitrate or the
// encoder quality changes, since both change the config asked).
//
// The question is the same one the sink asks (pickVideoConfig in
// exportSink.mp4.js), with the bitrate and latency mode the export would use, so
// a size and rate the window offers starts, and one it greys out would not.
// Nothing is encoded. Other platforms may answer differently, so nothing here is
// hard-coded: every size and rate is asked.
//
// probeExportCapability(settings, { encoders }) → Promise of
//   { known: false }                       no VideoEncoder, or a check threw: disable nothing
//   { known: true, table }                 table[sizeKey][fps] → boolean (EXPORT_RESOLUTIONS keys,
//                                          EXPORT_FPS values)
// effectiveExportChoice(table, resolution, fps) → { resolution, fps } the window
//   shows and exports, or null when nothing at all is supported. A supported choice
//   is kept. Otherwise the resolution becomes the largest supported size not above
//   the choice (else the smallest one above it); then the frame rate becomes the
//   highest supported rate not above the choice at that size (else the lowest one
//   above it). The stored settings are never changed by this.

import { EXPORT_FPS, EXPORT_RESOLUTIONS, bitrateFor, encoderLatencyMode } from './exportSettings.js';
import { pickVideoConfig } from './exportSink.mp4.js';

export const SIZE_KEYS = Object.freeze(Object.keys(EXPORT_RESOLUTIONS));

export async function probeExportCapability(settings, { encoders = globalThis } = {}) {
  if (!encoders || !encoders.VideoEncoder) return { known: false };
  const latencyMode = encoderLatencyMode(settings);
  const jobs = [];
  for (const r of SIZE_KEYS) {
    const { width, height } = EXPORT_RESOLUTIONS[r];
    for (const fps of EXPORT_FPS) {
      const videoBitrate = bitrateFor(settings, width, height, fps);
      jobs.push(
        pickVideoConfig({ width, height, fps, videoBitrate, latencyMode, encoders }).then((pick) => ({ r, fps, ok: pick !== null })),
      );
    }
  }
  let answers;
  try {
    answers = await Promise.all(jobs);
  } catch {
    return { known: false };
  }
  const table = {};
  for (const r of SIZE_KEYS) table[r] = {};
  for (const { r, fps, ok } of answers) table[r][fps] = ok;
  return { known: true, table };
}

const sizeWorks = (table, r) => EXPORT_FPS.some((fps) => table[r][fps]);

// The supported size nearest the choice: the largest not above it, else the smallest above it.
function nearestSize(table, resolution) {
  const width = (r) => EXPORT_RESOLUTIONS[r].width;
  const working = SIZE_KEYS.filter((r) => sizeWorks(table, r));
  const below = working.filter((r) => width(r) <= width(resolution));
  if (below.length) return below.reduce((a, b) => (width(b) > width(a) ? b : a));
  return working.reduce((a, b) => (width(b) < width(a) ? b : a));
}

// The supported rate nearest the choice at one size: the highest not above it, else the lowest above it.
function nearestFps(table, r, fps) {
  const working = EXPORT_FPS.filter((f) => table[r][f]);
  const below = working.filter((f) => f <= fps);
  if (below.length) return Math.max(...below);
  return Math.min(...working);
}

export function effectiveExportChoice(table, resolution, fps) {
  if (!SIZE_KEYS.some((r) => sizeWorks(table, r))) return null;
  const r = sizeWorks(table, resolution) ? resolution : nearestSize(table, resolution);
  const f = table[r][fps] ? fps : nearestFps(table, r, fps);
  return { resolution: r, fps: f };
}
