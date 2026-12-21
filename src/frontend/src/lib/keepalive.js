// Replay keep-alive — the mini-player dock's pure navigation state.
//
// Leaving the replay route used to destroy Replay (App.svelte's view
// {#if} chain), so every return re-ran the whole load chain (replay meta
// + sidecar fetch/parse + engine rebuild) and lost the playhead. The
// keep-alive keeps ONE Replay component mounted for the life of the
// record: the replay route is the expanded view, and ANY other route
// keeps the instance alive too — minimized (the dock) it floats over
// every view, reached by a top-level tab it is hidden and paused until
// the user returns to that match's replay. Only the dock's close (X),
// a different replay id, or cold start destroys it.
//
// Everything here is pure (prev state + route + hash → next state) so
// the scope rules and the resume rule are unit-testable:
//   node --test src/lib/keepalive.test.js   (from frontend/)
// App.svelte owns the instance record in $state and calls these — there
// is deliberately NO persistent store: sessionStorage / localStorage
// stay forbidden (AGENTS: component state + the route query are the
// only DURABLE nav state). The one sanctioned module-scoped view-state
// exception is the process-scoped registry (viewstate.svelte.js):
// non-navigation state only, for the life of the process — it never
// holds anything that is or should be a link, and this dock's record
// stays exactly where it belongs, in App.svelte's $state.

// nextReplayAlive — THE keep-alive transition: given the previous
// instance record (null = none), the parsed current route and the raw
// location hash, returns the record to hold:
//   replay/:id          → { id, hash }: created fresh, or REFRESHED when
//                         an instance for that id already exists — the
//                         captured hash is the live replay hash (filter,
//                         scope, loop/sel entry params, back …; a ?
//                         tick= riding along is consumed by
//                         nav.expandReplayHash on expand — the playhead
//                         lives in the engine), updated on every
//                         replay-route navigation so the expand path
//                         always carries the latest state. Same id ⇒ App's {#key id} does NOT
//                         remount: a filter change (or a
//                         same-id jump) keeps the running instance.
//   any other route     → prev UNCHANGED: the instance survives and its
//                         hash stays FROZEN at leave-time (expanding
//                         later rewrites only ?back= — see
//                         nav.expandReplayHash). A different match's
//                         route, a top-level tab, anything.
//   no route            → null (defensive: nothing to hold).
export function nextReplayAlive(prev, route, hash) {
  if (!route) return null;
  if (route.name === 'replay') return { id: route.id, hash: String(hash ?? '') };
  return prev ?? null;
}

// nextDocked — whether the kept-alive instance is shown as the mini dock
// (true) or hidden (false) on a non-replay route. Minimize sets it true
// (App's onMinimize, before the navigation back to the origin); arriving
// on the replay route always clears it (the expanded view owns the
// screen); any other route leaves it as it was, so a top-level tab
// reached straight from the expanded replay hides the instance instead
// of docking it.
export function nextDocked(prev, route, minimized) {
  if (!route || route.name === 'replay') return false;
  return minimized === true || prev === true;
}

// Mini-dock size: MINI_STEPS steps from the minimum (step 0, the
// original 320×220 panel) up to roughly twice that (step 2 = 640×440),
// with one midpoint step (step 1 = 480×330). The aspect ratio of the frame
// is kept. Session-only (App's $state).
export const MINI_STEPS = 2;
const MINI_MIN_W = 320;
const MINI_STEP_W = 160;
const MINI_ASPECT = 220 / 320;

// nextMiniStep — clamp(step + delta) into 0…MINI_STEPS; non-numbers → 0.
export function nextMiniStep(step, delta) {
  const s = Number.isFinite(step) ? step : 0;
  return Math.min(MINI_STEPS, Math.max(0, s + delta));
}

// miniSizePx — { w, h } in px for a step (clamped first).
export function miniSizePx(step) {
  const w = MINI_MIN_W + nextMiniStep(step, 0) * MINI_STEP_W;
  return { w, h: Math.round(w * MINI_ASPECT) };
}

// shouldResumeOnReturn — THE resume rule of the dock (the same "never
// resume a user's pause" contract as roadmap/replay-playback.md's
// pausedByHover). Deactivating (leaving the replay route) records
// wasPlaying from these two facts:
//   engine not built yet → true: the initial load is still in flight
//     and a fresh entry AUTOPLAYS, so the load finishing — before OR
//     after the user returns — must land playing (startEngine never
//     autoplays while inactive; activation applies this flag);
//   engine playing       → true: keeps playing while docked; return resumes;
//   engine paused        → false: the user paused deliberately —
//     expanding must keep it paused.
export function shouldResumeOnReturn(engineExists, enginePlaying) {
  return !engineExists || enginePlaying === true;
}

// backOrigin — the current hash as a ?back= origin VALUE ("match/5/
// economy", "match/5/round/3?…"): location.hash minus the leading '#'
// and '/' (goBack/nav prepend the '/' again). Used when the dock
// expands: the replay's return trip (the Minimize cell — and Close,
// which exits before its teardown) must return to the tab the user was
// ACTUALLY on, not to the entry-time origin captured in ?back=.
export function backOrigin(hash) {
  return String(hash || '').replace(/^#\/?/, '');
}
