// The owner lifetime of a component read. One owner is created per mounted
// component frame (ComponentFrame.svelte) and handed to the frame's read API.
// The frame ends it in its teardown; from then on every read made through
// that API refuses before it starts (no cache, no drainer, no backend call).
//
// A refused read rejects with OwnerGoneError. It is a quiet cancel, never a
// user-visible failure: the read API does not report it into the frame's
// banner, and progressive.js leaves the slot as it was (see those modules).

export const OWNER_GONE_MESSAGE = 'The component that made this read has gone';

export class OwnerGoneError extends Error {
  constructor() {
    super(OWNER_GONE_MESSAGE);
    this.name = 'OwnerGoneError';
  }
}

// createOwner makes a live owner. end() marks it dead; it is never revived, and
// a second end() does nothing. onEnd(fn) runs fn once, when the owner ends, and
// returns an unsubscribe. onEnd on an owner that has already ended runs fn at
// once, so a subscriber never misses the end.
export function createOwner() {
  let alive = true;
  const listeners = new Set();
  return Object.freeze({
    alive: () => alive,
    end: () => {
      if (!alive) return;
      alive = false;
      const entries = [...listeners];
      listeners.clear();
      for (const entry of entries) entry.fn();
    },
    onEnd: (fn) => {
      if (!alive) {
        fn();
        return () => {};
      }
      const entry = { fn };
      listeners.add(entry);
      return () => {
        listeners.delete(entry);
      };
    },
  });
}

// LIVE_OWNER is the owner of a read with no mounted frame (tests, services):
// it is always alive, ending it does nothing, and it never calls onEnd listeners.
export const LIVE_OWNER = Object.freeze({ alive: () => true, end: () => {}, onEnd: () => () => {} });

// isOwnerGone says whether a rejection is the typed owner-gone refusal.
export function isOwnerGone(err) {
  return err instanceof OwnerGoneError || (err != null && err.name === 'OwnerGoneError');
}
