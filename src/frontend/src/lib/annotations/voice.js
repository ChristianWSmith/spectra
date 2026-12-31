// Voice notes on the frontend: the recorder controller (the editor's voice note and the settings
// test both drive one) and the note player (WebAudio, started by a press only).
//
// The recorder asks the Go side to start and stop; the Go side owns the device and the file. The
// level and elapsed time are read by polling Status while a recording runs. The player fetches the
// stored bytes and decodes them with WebAudio; no <audio src> is used, so the decoded buffer is the
// only thing that plays.
import { annotations as A } from '../strings/annotations.js';
import { refusalText } from './records.js';

// The meter and the clock read the Go side this often while a recording runs.
const POLL_MS = 100;

// formatElapsed(ms) is m:ss, or h:mm:ss from an hour: the recording's clock.
export function formatElapsed(ms) {
  const total = Math.max(0, Math.floor((Number(ms) || 0) / 1000));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = String(total % 60).padStart(2, '0');
  if (h > 0) return `${h}:${String(m).padStart(2, '0')}:${s}`;
  return `${m}:${s}`;
}

// clockText(seconds) is mm:ss with two digits each (00:01, 00:07), for a voice note's progress and length.
export function clockText(seconds) {
  const total = Math.max(0, Math.floor(Number(seconds) || 0));
  return `${String(Math.floor(total / 60)).padStart(2, '0')}:${String(total % 60).padStart(2, '0')}`;
}

// meterPercent(level) is a 0..1 level as a 0..100 width for the meter, clamped. The level is an RMS
// value, so a speaking voice sits well below full scale; it is stretched so that it reads mid-meter.
export function meterPercent(level) {
  const v = Number(level);
  if (!Number.isFinite(v) || v <= 0) return 0;
  return Math.min(100, Math.round(Math.sqrt(Math.min(1, v)) * 100));
}

// createVoiceRecorder(ops, onChange) drives one recording. ops is { start, stop, discard, status }:
// start resolves to { device, fellBack }, stop to the recording's result, discard drops it, status
// to { recording, elapsedMs, level, error } of the running recording. onChange hears
// { recording, elapsedMs, level, fellBack, device, error } after every change. The poll runs only
// while a recording does, so an idle recorder costs nothing.
export function createVoiceRecorder(ops, onChange = () => {}) {
  let timer = null;
  let state = { recording: false, elapsedMs: 0, level: 0, fellBack: false, device: '', error: '' };
  const set = (patch) => {
    state = { ...state, ...patch };
    onChange(state);
  };
  const tick = async () => {
    try {
      const st = await ops.status();
      if (!st.recording) {
        stopPolling();
        set({ recording: false, elapsedMs: 0, level: 0, error: st.error || '' });
        return;
      }
      set({ elapsedMs: st.elapsedMs, level: st.level, error: st.error || '' });
    } catch {
      // A failed poll keeps the last reading; the stop or discard reports the failure.
    }
  };
  const startPolling = () => {
    stopPolling();
    timer = setInterval(tick, POLL_MS);
  };
  function stopPolling() {
    if (timer != null) clearInterval(timer);
    timer = null;
  }
  return {
    get recording() {
      return state.recording;
    },
    get state() {
      return state;
    },
    // start opens the device. A refusal rejects with the binding's error and leaves the recorder idle.
    async start() {
      if (state.recording) return;
      const r = await ops.start();
      set({ recording: true, elapsedMs: 0, level: 0, fellBack: !!r?.fellBack, device: r?.device ?? '', error: '' });
      startPolling();
    },
    // stop ends the recording and resolves to the ops' result (the stored note, or the test's bytes).
    async stop() {
      stopPolling();
      try {
        return await ops.stop();
      } finally {
        set({ recording: false, elapsedMs: 0, level: 0 });
      }
    },
    // discard drops the recording, if one runs. It never rejects: a device already released is fine.
    async discard() {
      stopPolling();
      if (!state.recording) return;
      set({ recording: false, elapsedMs: 0, level: 0 });
      try {
        await ops.discard();
      } catch {
        // Nothing to release.
      }
    },
    // destroy is for the owner's teardown: it drops a recording without waiting for the answer.
    destroy() {
      stopPolling();
      if (state.recording) void ops.discard().catch(() => {});
      state = { ...state, recording: false };
    },
  };
}

// recordingErrorText(err, fallback) is a recording refusal in our words. The missing platform support
// and the device's absence have their own sentences; any other refusal keeps the code's text.
export function recordingErrorText(err, fallback = A.voiceStartFailed) {
  const text = String(err?.message ?? err ?? '');
  if (/not available/.test(text)) return A.voiceUnavailable;
  return refusalText(err, fallback);
}

// fetchVoiceBytes reads a stored voice note's bytes by hash.
async function fetchVoiceBytes(sha256) {
  const res = await fetch(`/api/annotation-media/${sha256}`);
  if (!res.ok) throw new Error('audio_not_found');
  return res.arrayBuffer();
}

// createNotePlayer({ fetchBytes, makeContext, onChange }) plays one voice note at a time, by a press.
// toggle(sha) starts a note, or pauses it when it is the one playing, or resumes it where it was
// paused. positionOf(sha) is its progress, for the progress line. stop() ends whatever plays and keeps the pause positions of the notes it stopped; the
// replay's play and the editor's close call it. onChange hears the playing hash (or '') after each
// change. Decoded buffers are kept for the session.
export function createNotePlayer({
  fetchBytes = fetchVoiceBytes,
  makeContext = () => new (globalThis.AudioContext || globalThis.webkitAudioContext)(),
  onChange = () => {},
} = {}) {
  let ctx = null;
  let source = null;
  let playing = '';
  let startedAt = 0;
  let token = 0;
  const offsets = new Map();
  const buffers = new Map();

  const context = () => {
    if (!ctx) ctx = makeContext();
    return ctx;
  };
  const decode = (sha256) => {
    if (!buffers.has(sha256)) {
      const p = fetchBytes(sha256).then((bytes) => context().decodeAudioData(bytes));
      p.catch(() => buffers.delete(sha256));
      buffers.set(sha256, p);
    }
    return buffers.get(sha256);
  };
  const halt = () => {
    if (!source) return;
    const node = source;
    source = null;
    node.onended = null;
    try {
      node.stop();
    } catch {
      // Already ended.
    }
  };
  // position is where the playing note is, in its buffer's seconds.
  const position = () => (ctx ? Math.max(0, ctx.currentTime - startedAt) : 0);
  const set = (sha) => {
    playing = sha;
    onChange(playing);
  };

  return {
    get playing() {
      return playing;
    },
    // positionOf(sha256) is how far into the note playback is, in seconds: the playing note's live
    // position, or where a paused or stopped note was left (0 before it has played).
    positionOf(sha256) {
      return playing === sha256 ? position() : (offsets.get(sha256) ?? 0);
    },
    async toggle(sha256) {
      if (playing === sha256) {
        offsets.set(sha256, position());
        token += 1;
        halt();
        set('');
        return;
      }
      token += 1;
      const mine = token;
      halt();
      const buf = await decode(sha256);
      if (mine !== token) return;
      const c = context();
      if (c.state === 'suspended') await c.resume();
      const node = c.createBufferSource();
      node.buffer = buf;
      node.connect(c.destination);
      const offset = Math.min(offsets.get(sha256) ?? 0, Math.max(0, buf.duration - 0.01));
      node.onended = () => {
        if (source !== node) return;
        source = null;
        offsets.delete(sha256);
        set('');
      };
      source = node;
      startedAt = c.currentTime - offset;
      node.start(0, offset);
      set(sha256);
    },
    stop() {
      token += 1;
      if (playing) offsets.set(playing, position());
      halt();
      if (playing) set('');
    },
  };
}

// The replay's voice-note hooks. The notes panel registers a stop (it ends a recording and any note
// playing); the replay calls stopReplayAudioNotes when its playback starts, and the panel's teardown
// unregisters it, so nothing runs against an unmounted panel.
const stopHooks = new Set();

// onReplayAudioStop(fn) registers fn to run when the replay starts playing. Returns the unregister.
export function onReplayAudioStop(fn) {
  stopHooks.add(fn);
  return () => stopHooks.delete(fn);
}

// stopReplayAudioNotes runs every registered stop: a recording ends and a note stops playing.
export function stopReplayAudioNotes() {
  for (const fn of [...stopHooks]) fn();
}

// bytesOf(v) turns a binding's byte value (base64 text, or an array of bytes) into a Uint8Array.
export function bytesOf(v) {
  if (typeof v === 'string') {
    const bin = atob(v);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i += 1) out[i] = bin.charCodeAt(i);
    return out;
  }
  return new Uint8Array(v ?? []);
}

// playClip(bytes) plays one WAV clip once, decoded with WebAudio, and returns { stop }. The clip is
// not kept anywhere: the settings test plays its recording back with this and drops it.
export function playClip(bytes, { makeContext = () => new (globalThis.AudioContext || globalThis.webkitAudioContext)() } = {}) {
  const c = makeContext();
  let node = null;
  const ready = c.decodeAudioData(bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength)).then(async (buf) => {
    if (c.state === 'suspended') await c.resume();
    node = c.createBufferSource();
    node.buffer = buf;
    node.connect(c.destination);
    node.start(0);
  });
  return {
    ready,
    stop() {
      try {
        node?.stop();
      } catch {
        // Already ended.
      }
      void c.close?.();
    },
  };
}
