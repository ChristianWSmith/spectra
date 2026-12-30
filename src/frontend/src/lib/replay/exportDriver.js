// exportDriver — the browser-side frame loop for "Export video".
//
// Given the export settings and a scene (renderer, canvas, optional virtual
// clock and audio source), runExport():
//   1. builds the tick schedule (exportPlan.js buildExportPlan);
//   2. checks the destination is an .mp4 path, then creates the MP4 sink, so a
//      bad destination or an unsupported encoder fails before a session exists;
//   3. opens a session through the transport (the Go side takes the budget
//      token at start; the driver never touches a token);
//   4. per output frame: renderer.prepareFrame(tick) (the frame's camera, stamped
//      once, nothing painted), await its tiles (every tile the frame needs is
//      decoded, or failed), renderer.renderFrame(tick, note), encode the canvas,
//      encode the audio block(s) due by the frame's end, advance the virtual
//      clock, and stream every MP4 byte that is ready to the session in index
//      order. A note's hold (exportPlan.js) renders once, at its first frame,
//      with the note's callout (renderer.prepareCallout(note) first, which paints
//      the note's text and pictures); its other frames re-encode that canvas, and
//      their audio is silence, since game time is held;
//   5. flushes the encoders, sends the rest, and finishes the session, which
//      moves the file to `dest` (the path the caller's save dialog chose).
//
// Outcomes: resolves { state: 'done', result } on success, or { state:
// 'cancelled' } when `signal` aborts. Any render, encode, transport or finish
// error cancels the session (never left open), then rejects with the error.
//
// Pure in the sense that it has no DOM and no globals of its own: the scene,
// transport and sink factory are injected. The transport real wiring lives in
// exportTransport.js.

import { buildExportPlan, frameTick, frameTimeMs } from './exportPlan.js';
import { createMp4Sink } from './exportSink.mp4.js';
import { isExportDestination } from './exportSettings.js';

// Largest single chunk the driver posts. The Go route caps a chunk at 8 MiB.
export const MAX_CHUNK_BYTES = 4 << 20;
// Audio is encoded in fixed 20 ms blocks (Opus's native frame size).
const AUDIO_BLOCK_SEC = 0.02;
// A keyframe every this many seconds of output.
const DEFAULT_KEYFRAME_SEC = 2;

function abortError() {
  const e = new Error('export cancelled');
  e.name = 'AbortError';
  return e;
}

function isAbort(err) {
  return err && err.name === 'AbortError';
}

function throwIfAborted(signal) {
  if (signal && signal.aborted) throw abortError();
}

// untilAborted(promise, signal): the promise, or the abort error as soon as signal aborts,
// so a cancel ends a tile wait in progress rather than after it.
function untilAborted(promise, signal) {
  if (!signal) return promise;
  return new Promise((resolve, reject) => {
    const onAbort = () => reject(abortError());
    signal.addEventListener('abort', onAbort, { once: true });
    promise.then(
      (v) => {
        signal.removeEventListener('abort', onAbort);
        resolve(v);
      },
      (e) => {
        signal.removeEventListener('abort', onAbort);
        reject(e);
      },
    );
  });
}

// planExport(settings) — the plan the driver renders. Exported so the host can
// build the virtual clock from the same schedule (createExportClock(plan)).
// settings.callouts ({ notes, holdFrames }, optional) holds the replay on each note.
export function planExport(settings) {
  if (!settings || typeof settings !== 'object') throw new RangeError('export needs a settings object');
  const callouts = settings.callouts || null;
  return buildExportPlan({
    startTick: settings.startTick,
    endTick: settings.endTick,
    fps: settings.fps,
    speed: settings.speed,
    tickRate: settings.tickRate,
    skipFreeze: settings.skipFreeze === true,
    rounds: settings.rounds || [],
    notes: callouts ? callouts.notes : [],
    noteFrames: callouts ? callouts.holdFrames : 0,
  });
}

// silentBlock(channels, samples) — the planar silence of one audio block (a held moment).
function silentBlock(channels, samples) {
  return Array.from({ length: channels }, () => new Float32Array(samples));
}

// game tick at output time tSec, linearly between the plan's frame ticks. Past
// the last frame it extrapolates one step per frame, so the final audio block
// maps onto the schedule's end.
function tickAtSec(plan, tSec) {
  const idx = tSec * plan.fps;
  const i0 = Math.floor(idx);
  const frac = idx - i0;
  const last = plan.frameCount - 1;
  // Past the last frame the schedule continues one step per frame, so the map
  // stays monotonic (the final audio block runs past the last frame).
  const tickAtIndex = (k) => (k <= last ? frameTick(plan, k) : frameTick(plan, last) + (k - last) * plan.step);
  const a = tickAtIndex(i0);
  const b = tickAtIndex(i0 + 1);
  return a + (b - a) * frac;
}

// runExport(opts) — opts:
//   settings   {
//     startTick, endTick, tickRate, fps, speed?, skipFreeze?, rounds?,
//     width, height,                      the canvas size the scene draws at
//     audio?: boolean, sampleRate? (48000), channels? (2),
//     videoBitrate?, latencyMode? ('quality' | 'realtime'), keyframeSec? (2)
//   }
//   scene      {
//     renderer: { prepareFrame(tick) -> { tilesReady }, renderFrame(tick, note),
//                 prepareCallout(note) -> Promise } (note null on a frame without a hold),
//                                         the replay renderer, export-sized
//     canvas,                             the canvas renderFrame paints
//     clock?:   { frameIndex(), advance() }, the virtual clock (exportClock.js),
//                                         fresh at frame 0; advanced per frame
//     audio?:   { render({fromTick, toTick, samples, sampleRate, channels}) }
//               -> Promise<Float32Array[]>  planar, one array per channel
//   }
//   transport  { start() -> id, chunk(id, index, bytes), finish(id, dest) ->
//                result, cancel(id) }
//   dest       the destination path the save dialog returned (required)
//   signal?    AbortSignal; aborting cancels the export
//   onProgress?({ frame, frameCount, tick })
//   sinkFactory?  the sink factory (default createMp4Sink); tests inject a fake
export async function runExport({
  settings,
  scene,
  transport,
  dest,
  signal = null,
  onProgress = null,
  sinkFactory = null,
}) {
  if (!scene || !scene.renderer || typeof scene.renderer.renderFrame !== 'function'
    || typeof scene.renderer.prepareFrame !== 'function') {
    throw new RangeError('runExport needs a scene with renderer.prepareFrame and renderer.renderFrame');
  }
  if (!scene.canvas) throw new RangeError('runExport needs scene.canvas');
  if (!transport || typeof transport.start !== 'function' || typeof transport.chunk !== 'function'
    || typeof transport.finish !== 'function' || typeof transport.cancel !== 'function') {
    throw new RangeError('runExport needs a transport with start, chunk, finish and cancel');
  }
  if (typeof dest !== 'string' || dest === '') throw new RangeError('runExport needs a destination path');
  if (!isExportDestination(dest)) throw new RangeError(`export destination must end in .mp4 (got ${dest})`);
  const plan = planExport(settings);
  const { fps, frameCount } = plan;
  const width = settings.width;
  const height = settings.height;
  const audioOn = settings.audio === true;
  const sampleRate = settings.sampleRate ?? 48000;
  const channels = settings.channels ?? 2;
  if (audioOn) {
    if (!scene.audio || typeof scene.audio.render !== 'function') {
      throw new RangeError('audio export needs scene.audio.render');
    }
    if (!Number.isInteger(sampleRate) || sampleRate <= 0 || Math.round(sampleRate * AUDIO_BLOCK_SEC) !== sampleRate * AUDIO_BLOCK_SEC) {
      throw new RangeError(`sampleRate ${sampleRate} must give whole 20 ms blocks`);
    }
  }
  if (scene.clock && scene.clock.frameIndex() !== 0) throw new RangeError('scene.clock must start at frame 0');

  const keyEvery = Math.max(1, Math.round(fps * (settings.keyframeSec ?? DEFAULT_KEYFRAME_SEC)));
  const blockSamples = Math.round(sampleRate * AUDIO_BLOCK_SEC);
  const totalSamples = audioOn ? Math.ceil(plan.durationSec * sampleRate) : 0;

  let sink = null;
  let sessionId = null;
  const pending = [];
  let nextIndex = 0;
  let audioPos = 0;

  // onData: the sink's bytes, split so no single chunk exceeds MAX_CHUNK_BYTES.
  const onData = (bytes) => {
    for (let off = 0; off < bytes.length; off += MAX_CHUNK_BYTES) {
      pending.push(bytes.subarray(off, Math.min(bytes.length, off + MAX_CHUNK_BYTES)));
    }
  };
  const sendPending = async () => {
    while (pending.length > 0) {
      throwIfAborted(signal);
      const bytes = pending.shift();
      await transport.chunk(sessionId, nextIndex, bytes);
      nextIndex += 1;
    }
  };

  // pumpAudio(untilSec) — encodes every audio block that starts before untilSec. A block whose
  // middle falls in a note's hold is silence: game time does not advance there, so the audio
  // renderer is not asked for those ticks. After the hold the tick map continues, so the audio
  // is back in step with the frames.
  const pumpAudio = async (untilSec) => {
    while (audioPos < totalSamples && audioPos / sampleRate < untilSec) {
      throwIfAborted(signal);
      const samples = Math.min(blockSamples, totalSamples - audioPos);
      const t0 = audioPos / sampleRate;
      const t1 = (audioPos + samples) / sampleRate;
      const midFrame = Math.min(frameCount - 1, Math.floor(((t0 + t1) / 2) * fps));
      const from = tickAtSec(plan, t0);
      const to = tickAtSec(plan, t1);
      const held = plan.holdOf[midFrame] >= 0;
      const planes = held || !(to > from)
        ? silentBlock(channels, samples)
        : await scene.audio.render({ fromTick: from, toTick: to, samples, sampleRate, channels });
      if (!Array.isArray(planes) || planes.length !== channels || planes.some((p) => p.length !== samples)) {
        throw new RangeError(`audio render must return ${channels} planes of ${samples} samples`);
      }
      await sink.submitAudio(planes, Math.round(t0 * 1e6), signal);
      audioPos += samples;
    }
  };

  try {
    throwIfAborted(signal);
    const makeSink = sinkFactory || createMp4Sink;
    sink = await makeSink({
      width,
      height,
      fps,
      videoBitrate: settings.videoBitrate,
      latencyMode: settings.latencyMode,
      audio: audioOn ? { sampleRate, channels } : null,
      onData,
    });
    throwIfAborted(signal);

    sessionId = await transport.start(dest);
    let degradedFrames = 0;

    for (let i = 0; i < frameCount; i++) {
      throwIfAborted(signal);
      const tick = frameTick(plan, i);
      const hold = plan.holdOf[i];
      // A hold's first frame paints the moment with its callout; the rest of the hold
      // re-encodes that canvas, so the moment is drawn once however long it is held.
      if (hold < 0 || i === 0 || plan.holdOf[i - 1] !== hold) {
        const note = hold >= 0 ? plan.notes[hold] : null;
        if (note) await untilAborted(Promise.resolve(scene.renderer.prepareCallout(note)), signal);
        throwIfAborted(signal);
        // The camera of this frame is known before its tiles are chosen: the frame waits for
        // exactly the tiles it draws (exact, no coarser fallback), so every run is identical.
        const frame = scene.renderer.prepareFrame(tick);
        // tilesReady resolves { failed } (tiles that failed for good, drawn from a coarser
        // stand-in); the export finishes and says so once.
        const ready = await untilAborted(Promise.resolve(frame.tilesReady), signal);
        if (ready && ready.failed > 0) degradedFrames += 1;
        throwIfAborted(signal);
        scene.renderer.renderFrame(tick, note);
      }
      await sink.submitVideo(scene.canvas, Math.round(frameTimeMs(i, fps) * 1000), i % keyEvery === 0, signal);
      if (audioOn) await pumpAudio((i + 1) / fps);
      await sendPending();
      if (scene.clock && i + 1 < frameCount) scene.clock.advance();
      if (onProgress) onProgress({ frame: i + 1, frameCount, tick });
    }

    if (audioOn) await pumpAudio(Infinity);
    throwIfAborted(signal);
    await sink.flush();
    await sendPending();
    sink.close();
    sink = null;

    const result = await transport.finish(sessionId, dest);
    sessionId = null;
    return { state: 'done', result, degraded: degradedFrames > 0 };
  } catch (err) {
    if (sink) {
      try {
        sink.close();
      } catch {
        // the sink is already torn down
      }
    }
    if (sessionId !== null) {
      try {
        await transport.cancel(sessionId);
      } catch {
        // the session may already be terminal on the Go side
      }
      sessionId = null;
    }
    if (isAbort(err)) return { state: 'cancelled' };
    throw err;
  }
}
