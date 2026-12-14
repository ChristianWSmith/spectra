// lib/replay/selfkill.js — THE frontend disconnect-self-kill criterion.
//
// At a disconnect/kick the game fires a World self-kill on that player's
// exact tick (extract's criterion: same-tick `World` self-kill for the
// identity that disconnected — agg.disconnectTick / flushWorldSelf). The
// KILL ROW STAYS IN THE EVENTS (records stay records), but it is not a
// death that happened — it is a disconnect side effect, so surfaces that
// RENDER a death line suppress it under this ONE predicate while the
// disconnect line itself renders (owner ruling 2026-11-18: "he gets a
// self-kill death feed line and then a disconnect line — should be just
// disconnect. Happens for the bot too" — the criterion is per-PLAYER:
// whoever's disconnect it is, human or bot).
//
// This is the narrow, dated exception to the "event surfaces record what
// happened" stance: a disconnect self-kill is not an event-shaped fact
// worth showing — it never renders on the feed list, the kill ticker or
// the death marker. Raw event reads, the events table and CSV/JSON
// exports keep the record untouched.
//
// Homes: the stored credit (analytics/killcredit.go — the
// is_leaver_self_kill flag the playhead stats fold reads, livestats.js)
// computes the criterion ONCE at analyze time; this module is only the
// RENDER gate that reads the flag back. Replay never re-derives the
// predicate from the disconnect rows: the flag is the stored counterpart
// of the rule (Replay sidecar one-to-one ruling), and a kill row whose
// flag is NULL — the analysis is pending, so the answer is not stored —
// is never suppressed (fail toward SHOWING, never toward hiding a real
// death: the same direction an absent disconnect set always had).

// isDisconnectSelfKill — THE predicate: is this row the stored disconnect
// self-kill artifact? A kill row (the flag exists only on kill rows —
// mergeAnalysis stamps it there) whose STORED kill_credit flag
// is_leaver_self_kill reads true. Anything else — a genuine world-hazard
// self-kill (flag false), an ordinary kill, a non-kill row, or a kill
// whose flag is null because the analysis is pending — is NOT the
// artifact and renders as before.
export function isDisconnectSelfKill(row) {
  if (!row || row.kind !== 'kill') return false;
  return row.isLeaverSelfKill === true;
}
