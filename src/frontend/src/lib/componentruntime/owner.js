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

// createOwner makes a live owner. end() marks it dead; it is never revived.
export function createOwner() {
  let alive = true;
  return Object.freeze({
    alive: () => alive,
    end: () => {
      alive = false;
    },
  });
}

// LIVE_OWNER is the owner of a read with no mounted frame (tests, services):
// it is always alive and ending it does nothing.
export const LIVE_OWNER = Object.freeze({ alive: () => true, end: () => {} });

// isOwnerGone says whether a rejection is the typed owner-gone refusal.
export function isOwnerGone(err) {
  return err instanceof OwnerGoneError || (err != null && err.name === 'OwnerGoneError');
}
