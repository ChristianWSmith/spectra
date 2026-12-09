// THE session-wide decoded-sound bank (replay sound effects). Every
// manifest URL is fetched and decoded ONCE per app session and the
// AudioBuffer is kept for the rest of the session, so a replay opens with
// its sounds already decoded instead of decoding ~450 files while playback
// runs (the owner's probe: 458 decodes in the first 5.5 s of play).
//
//   • warm()          — idle warm-up: queue every manifest URL the bank
//                       lacks and drain the queue at WARM_CONCURRENCY (2),
//                       yielding before each file. Idempotent: a second
//                       call with nothing new does no work. A call that
//                       arrives mid-pass re-reads the manifest when the
//                       pass ends, so new URLs are picked up.
//   • beginUrgent(urls) — a replay opened: its URLs jump to the FRONT of the
//                       queue (in the given order), the limit rises to
//                       URGENT_CONCURRENCY (6, the old preload pool), and
//                       the yields stop. The returned release() ends the
//                       urgency; with no replay active the limit drops back
//                       to idle. Nothing blocks on the bank: a cue whose
//                       buffer is not ready yet is simply silent (pickReady).
//   • whenDecoded(url)— the buffer for a URL: the cached one, the in-flight
//                       decode (concurrent requests share ONE decode), or a
//                       fresh decode through the bank's slot limiter.
//                       Rejects on failure; failures are not cached.
//   • ensureDecoded(urls, {timeoutMs}) — a replay is about to start: raise
//                       urgency for its URLs and resolve once every one is
//                       decoded or failed, or when timeoutMs elapses, whichever
//                       is first. Never rejects. Urgency is released on
//                       settle; any URL still decoding keeps going in the
//                       background at the idle limit.
//   • getBuffer(url)  — the cached buffer or null (never decodes).
//   • reset()         — drop everything. Called when an extraction ends: a
//                       re-extraction can rewrite files under the same URL,
//                       so old decodes may be stale. Engines that already
//                       hold a buffer keep their reference.
//
// Decode context: decodeAudioData needs a BaseAudioContext, and the bank
// runs at app start, before any playback AudioContext exists (the Replay's
// primeAudioContext creates it on first open, and a context created before a
// user gesture may be autoplay-suspended). An OfflineAudioContext is not
// subject to the autoplay policy, so it is the decode context. Its sample
// rate is BANK_RATE (48 kHz, the usual device rate). decodeAudioData
// resamples to the context's rate; a playback context at another rate only
// costs a resample at play time, which the AudioBufferSourceNode does itself.
// One OfflineAudioContext is shared, since it is never rendered.
//
// Memory: the decoded bank is ~120–135 MB of float32 PCM for the full
// manifest (≈445 s of audio) and is held until reset().

import { loadSoundManifest } from './soundmanifest.js';
import { frameProbe } from './frameprobe.js';

export const BANK_RATE = 48000;
// Idle warm-up concurrency: low, so the pass never competes with startup.
export const WARM_CONCURRENCY = 2;
// Urgent (a replay is opening) concurrency: the old per-replay pool size.
export const URGENT_CONCURRENCY = 6;
// requestIdleCallback's own deadline: an idle slot that never comes still
// starts the warm pass within this many ms.
const IDLE_TIMEOUT_MS = 3000;
// ensureDecoded's default deadline: the replay's load gate never waits longer
// than this, even when the bank is far behind (the rest keeps decoding).
export const ENSURE_DECODED_TIMEOUT_MS = 8000;

function offlineContextCtor() {
  const root = globalThis.window || globalThis;
  return root.OfflineAudioContext || root.webkitOfflineAudioContext || null;
}

// Audio decoding is possible only where an OfflineAudioContext exists.
export function canDecodeAudio() {
  return typeof offlineContextCtor() === 'function';
}

function defaultDecodeContext() {
  const Ctor = offlineContextCtor();
  return new Ctor(1, 1, BANK_RATE);
}

const yieldToEventLoop = () => new Promise((r) => setTimeout(r, 0));

// manifestSoundUrls — every distinct URL the manifest lists, in manifest order.
// The replay's sound set: sfx preload and ensureDecoded both read it here.
export function manifestSoundUrls(manifest) {
  const seen = new Set();
  if (manifest && manifest.sounds) {
    for (const urls of Object.values(manifest.sounds)) {
      if (!Array.isArray(urls)) continue;
      for (const u of urls) seen.add(u);
    }
  }
  return [...seen];
}

// createSoundBank — the bank with its collaborators injected (tests pass
// fakes; the app uses the singleton below).
export function createSoundBank({
  loadManifest = loadSoundManifest,
  fetchFn = (url) => fetch(url, { cache: 'force-cache' }),
  makeDecodeContext = defaultDecodeContext,
  idleConcurrency = WARM_CONCURRENCY,
  urgentConcurrency = URGENT_CONCURRENCY,
  yieldFn = yieldToEventLoop,
  now = () => performance.now(),
  canDecode = canDecodeAudio,
} = {}) {
  const buffers = new Map(); // url → AudioBuffer
  const inflight = new Map(); // url → Promise<AudioBuffer> (one decode per URL)
  const queue = []; // warm/urgent work, front first (urls not yet started)
  const stats = { decoded: 0, failed: 0, passes: 0 };
  let generation = 0; // bumped by reset(): stale decodes never land in the bank
  let decodeCtx = null; // the shared OfflineAudioContext (built on first decode)
  let warming = null; // the running warm chain's promise
  let rerun = false; // a warm call arrived while a pass was running
  let draining = null; // the running queue drain (lanes), if any
  let urgentCount = 0; // replays whose preload is still pending
  let active = 0; // decodes holding a slot
  const waiters = []; // resolvers waiting for a slot

  const limit = () => (urgentCount > 0 ? urgentConcurrency : idleConcurrency);
  const isUrgent = () => urgentCount > 0;

  // Slot limiter: at most limit() decodes in flight. Re-checked on every
  // wake, so raising or lowering the limit takes effect at once (kick).
  function acquire() {
    return (async () => {
      while (active >= limit()) {
        await new Promise((r) => waiters.push(r));
      }
      active++;
    })();
  }
  function release() {
    active--;
    kick();
  }
  function kick() {
    for (const w of waiters.splice(0)) w();
  }

  function decodeContext() {
    if (!decodeCtx) decodeCtx = makeDecodeContext();
    return decodeCtx;
  }

  // startLoad — fetch + decode one URL. `holdsSlot` is true when the caller
  // (a queue lane) already holds the slot; otherwise this acquires one.
  function startLoad(url, holdsSlot) {
    const gen = generation;
    const p = (async () => {
      if (!holdsSlot) await acquire();
      try {
        const res = await fetchFn(url);
        if (!res || !res.ok) {
          throw new Error(`sound unavailable (HTTP ${res ? res.status : 'no response'})`);
        }
        const raw = await res.arrayBuffer();
        const buf = await decodeContext().decodeAudioData(raw);
        if (gen === generation) buffers.set(url, buf);
        stats.decoded++;
        return buf;
      } catch (e) {
        stats.failed++;
        throw e;
      } finally {
        if (!holdsSlot) release();
      }
    })();
    inflight.set(url, p);
    const done = () => {
      if (inflight.get(url) === p) inflight.delete(url);
    };
    p.then(done, done);
    return p;
  }

  function whenDecoded(url) {
    const hit = buffers.get(url);
    if (hit) return Promise.resolve(hit);
    const pending = inflight.get(url);
    if (pending) return pending;
    return startLoad(url, false);
  }

  // drain — the queue lanes. Each lane takes a slot BEFORE it takes the next
  // URL, so a URL that sits in the queue is always the next one to start and
  // a prioritize() call reorders everything not yet started. Lanes exit when
  // the queue is empty; ensureDraining restarts them when work arrives.
  function ensureDraining() {
    if (draining) return draining;
    const lanes = Array.from({ length: Math.max(urgentConcurrency, idleConcurrency) }, async () => {
      for (;;) {
        await acquire();
        const url = queue.shift();
        if (url === undefined) {
          release();
          return;
        }
        try {
          if (buffers.has(url) || inflight.has(url)) continue;
          if (!isUrgent()) await yieldFn();
          if (!buffers.has(url) && !inflight.has(url)) {
            await startLoad(url, true).catch(() => {});
          }
        } finally {
          release();
        }
      }
    });
    draining = Promise.all(lanes).then(() => {}).finally(() => {
      draining = null;
      if (queue.length > 0) ensureDraining();
    });
    return draining;
  }

  // enqueue — append the URLs the bank lacks (deduplicated, not yet queued).
  function enqueue(urls, front) {
    const fresh = [];
    const seen = new Set();
    for (const u of urls) {
      if (seen.has(u) || buffers.has(u) || inflight.has(u)) continue;
      seen.add(u);
      fresh.push(u);
    }
    if (front) {
      const rest = queue.filter((u) => !seen.has(u));
      queue.splice(0, queue.length, ...fresh, ...rest);
    } else {
      for (const u of fresh) if (!queue.includes(u)) queue.push(u);
    }
    if (fresh.length > 0) ensureDraining();
  }

  // warm — the idle warm chain (see the header). Passes re-read the manifest
  // until no call arrived mid-pass.
  function warm() {
    if (warming) {
      rerun = true;
      return warming;
    }
    const t0 = now();
    warming = (async () => {
      try {
        do {
          rerun = false;
          stats.passes++;
          // The manifest memo: after an extraction it has been reset, so this
          // refetches and the new URLs are picked up here.
          const manifest = await loadManifest().catch(() => null);
          enqueue(manifestSoundUrls(manifest), false);
          if (draining) await draining;
        } while (rerun);
      } finally {
        warming = null;
        rerun = false;
        frameProbe.mark('sfx.bankWarm', now() - t0);
      }
    })();
    return warming;
  }

  const api = {
    warm,
    whenDecoded,
    // prioritize(urls) — move these URLs (in the given order) to the front of
    // the queue, starting work on them if idle. Used for the cues near the
    // playhead.
    prioritize(urls) {
      enqueue(urls, true);
    },
    // beginUrgent(urls) — a replay is opening: prioritize its URLs and lift the
    // limit until the returned release() runs.
    beginUrgent(urls) {
      urgentCount++;
      kick();
      enqueue(urls || [], true);
      let released = false;
      return () => {
        if (released) return;
        released = true;
        urgentCount--;
        kick();
      };
    },
    // ensureDecoded(urls, {timeoutMs}) — see the header. Resolves at once when
    // nothing is missing (or audio cannot decode here); otherwise it waits for
    // every missing URL to settle or for the deadline, whichever is first.
    ensureDecoded(urls, { timeoutMs = ENSURE_DECODED_TIMEOUT_MS } = {}) {
      const missing = [...new Set(urls || [])].filter((u) => !buffers.has(u));
      if (missing.length === 0 || !canDecode()) return Promise.resolve();
      const release = api.beginUrgent(missing);
      let timer = null;
      const deadline = new Promise((resolve) => {
        timer = setTimeout(resolve, timeoutMs);
      });
      // A failed decode counts as settled: its rejection is swallowed here
      // (the failure is already counted in stats and reported by the caller).
      const settled = Promise.all(missing.map((u) => api.whenDecoded(u).catch(() => null)));
      return Promise.race([settled, deadline]).then(() => {
        clearTimeout(timer);
        release();
      });
    },
    getBuffer(url) {
      return buffers.get(url) || null;
    },
    isDecoding(url) {
      return inflight.has(url);
    },
    reset() {
      generation++;
      buffers.clear();
      inflight.clear();
      queue.length = 0;
    },
    // progress — the counts the probe and tests read.
    progress() {
      return {
        ready: buffers.size,
        pending: inflight.size,
        queued: queue.length,
        decoded: stats.decoded,
        failed: stats.failed,
        passes: stats.passes,
        warming: warming !== null,
        urgent: urgentCount,
        limit: limit(),
      };
    },
  };
  return api;
}

// The app's one bank.
export const soundBank = createSoundBank();

// warmSounds — decode the whole manifest into the session bank (idempotent,
// re-runnable after an extraction). Resolves when the pass chain is done.
export function warmSounds() {
  return soundBank.warm();
}

export function getBuffer(url) {
  return soundBank.getBuffer(url);
}

export function whenDecoded(url) {
  return soundBank.whenDecoded(url);
}

// ensureDecoded — see the header: the replay load gate. Never rejects.
export function ensureDecoded(urls, opts) {
  return soundBank.ensureDecoded(urls, opts);
}

export function resetSoundBank() {
  soundBank.reset();
}

// scheduleSoundWarm — run warmSounds in idle time: requestIdleCallback where
// the webview has it (WebKitGTK may not), else a macrotask. Never throws; a
// failed pass is silent (the replay then decodes on demand).
export function scheduleSoundWarm() {
  const run = () => {
    warmSounds().catch(() => {});
  };
  const ric = globalThis.requestIdleCallback;
  if (typeof ric === 'function') ric(run, { timeout: IDLE_TIMEOUT_MS });
  else setTimeout(run, 0);
}
