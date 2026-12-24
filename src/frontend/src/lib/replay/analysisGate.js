// analysisGate — the export's wait for the replay's analysis stream to settle.
//
// The enemy-visibility read (Replay.svelte, the 'enemyVis' slot) feeds the radar
// gate and the team rows the HUD score line needs. Frame 0 of an export drawn before
// that read settles drops the score line. The gate says "the read has SETTLED":
// applied, or failed soft. It does not wait for a CURRENT stream: a match with no
// analysis stays pending for good, and waiting for CURRENT would block it forever.
//
// settle() is called by the read's apply and catch paths. wait() resolves true when
// settled, or false after timeoutMs (the export then starts anyway, with a warning),
// so a hung read can never block an export forever.

// The longest an export waits for the analysis read before starting anyway.
export const ANALYSIS_SETTLE_TIMEOUT_MS = 60000;

function abortError() {
  const err = new Error('the wait for the replay analysis was cancelled');
  err.name = 'AbortError';
  return err;
}

// createAnalysisGate({ timeoutMs, warn }) returns { settled, settle(), reset(), wait() }.
// reset() marks the gate unsettled again for a new load; waiters already waiting
// stay queued and resolve on the next settle or on their timeout.
export function createAnalysisGate({ timeoutMs = ANALYSIS_SETTLE_TIMEOUT_MS, warn = console.warn } = {}) {
  let settled = false;
  let waiters = [];

  return {
    get settled() {
      return settled;
    },
    settle() {
      if (settled) return;
      settled = true;
      const pending = waiters;
      waiters = [];
      for (const w of pending) w.release(true);
    },
    reset() {
      settled = false;
    },
    // wait(signal?) — an abort rejects with an AbortError and the start does not run.
    wait(signal = null) {
      if (signal && signal.aborted) return Promise.reject(abortError());
      if (settled) return Promise.resolve(true);
      return new Promise((resolve, reject) => {
        const drop = () => {
          clearTimeout(timer);
          if (signal) signal.removeEventListener('abort', onAbort);
          waiters = waiters.filter((w) => w !== waiter);
        };
        const waiter = {
          release(ok) {
            drop();
            resolve(ok);
          },
        };
        const onAbort = () => {
          drop();
          reject(abortError());
        };
        const timer = setTimeout(() => {
          warn(
            `export: the replay analysis did not settle within ${timeoutMs} ms; the export starts without it`,
          );
          waiter.release(false);
        }, timeoutMs);
        waiters.push(waiter);
        if (signal) signal.addEventListener('abort', onAbort, { once: true });
      });
    },
  };
}
