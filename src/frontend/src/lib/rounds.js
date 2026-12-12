import { winnerTeamKey } from './sideparity.js';
import { LAST_TICK } from './nav.js';
// Round helpers — the ONE frontend home for round rules: the
// round-number predicate (isCounted), the true-pistol-round rule
// (pistolRounds — round 1 + the first side flip), the round-number → start/end-tick
// lookups behind every "jump to round N" link and every round-span loop
// range, the scoreline-through-a-round aggregate, the round-option label
// every round <select> renders (roundScoreLabel), the round-group
// separator rule (the cadence + its gating over a rendered list) and the
// money-reset cadence it also spells (moneyResetIndexes).
// Pure functions, no services.
//
// Cross-layer cross-references:
//   - Go: analytics.CountedRounds (internal/analytics/analytics.go) —
//     today an IDENTITY over its input: the extractor discards
//     knife/warmup/post-match rounds at ingest (extract.agg.roundStart —
//     the rows are never stamped), so the rounds table holds only
//     counted play; its doc comment names this file.
//   - isCounted's rule (number >= 1) reads the numbering extract used to
//     stamp: the first real round is 1 and knife/warmup rounds took
//     NEGATIVE numbers (-2 knife, -1 warmup, round 0 never exists). New
//     imports carry no negative rows; a LEGACY match (imported before
//     the discard, never reprocessed) still does, and every rule here
//     tolerates them: roundIndexLabel renders their W/K letters, the
//     separator gating keeps them from shifting a marker, scoreThrough
//     keeps their wins out of the scoreline.
//   - the SQL twin `warmup = 0 AND pregame = 0` (store.GetEconomy) died
//     with the columns.
//
// Used by every round range/select (Heatmaps' from/to ranges, Match's
// chat round picker, FilterBar's round from/to bounds).

// isCounted reports whether a round row is counted play (number >= 1).
// Every STORED round is counted since the discard — over new data this
// is an identity (mirror: Go analytics.CountedRounds) — and the function
// survives as THE canonical guard for LEGACY negative rows wherever the
// cadence, score and stat math must not let them through: if a
// non-counted round ever reaches an input again, this is the ONE place
// the filter lives (never re-spell `number >= 1` at a call site).
export function isCounted(r) {
  return !!r && r.number >= 1;
}

// pistolRounds — THE true-pistol-round rule: the rounds a match starts
// with the free-pistol economy. Exactly two qualify, for ANY MR format:
// round 1 (the first half's pistol — structurally true under every
// format), and the round the FIRST SIDE FLIP lands on (the second
// half's pistol, i.e. half_length + 1: 13 under MR12, 16 under a legacy
// MR15, 9 under Wingman MR8). The flip is DERIVED from the match's own
// stored per-round sides — never hardcoded as 1 and 13 — so a format
// change cannot silently mark the wrong rounds. An overtime start is
// NEVER a pistol round: OT half starts reset money to $10,000, not the
// $800 pistol buy (CS2.md "Money resets"), and there is no side switch
// at OT start (CS2.md "MR12 regulation + MR3 overtime"), so round 25's
// sides differ from round 1's but round 25 is not the FIRST differing
// round and stays unmarked.
//
// Inputs, matching how the economy view loads them (helperdefs
// economyReads → SQL_SIDES): `roundNumbers` are the counted round
// numbers in order; `sideSamples` are the stored side rows as SQL
// returns them — [round, steam_id, side]. A round with no stored sample
// proves nothing and is skipped.
//
// FALLBACK: when the derivation is impossible — no side samples at all,
// or round 1 itself unsampled — the set is {1} only. Round 1 is a
// pistol round under every format, and UNDER-highlighting is the
// intended failure direction (the bug this rule fixed was overzealous
// marking of OT rounds).
//
// Cross-references: helperdefs.buildEconRows stamps `pistolRound` on
// every economy row from this ONE set (EconCurve's strip buttons,
// tooltip chip and cell title read the field — never re-derive at a
// call site); the money-reset cadence it must agree with is
// moneyResetIndexes below, and sideparity.flipIndexes is the canonical
// switch cadence this derivation observes without hardcoding. FE-only
// today (like separatorAfter): a future Go consumer moves it to
// internal/rules with the cross-language twin discipline.
export function pistolRounds(roundNumbers, sideSamples) {
  const rounds = (roundNumbers || []).map(Number).filter((n) => Number.isFinite(n));
  // Round 1 is a pistol round under every format, sampled or not.
  const set = new Set([1]);
  const sidesByRound = new Map();
  for (const s of sideSamples || []) {
    const n = Number(s[0]);
    if (!Number.isFinite(n) || s[1] == null || s[1] === '') continue;
    if (!sidesByRound.has(n)) sidesByRound.set(n, new Map());
    sidesByRound.get(n).set(String(s[1]), s[2] || '');
  }
  const base = sidesByRound.get(1);
  if (!base || base.size === 0) return set; // fallback: missing side data → round 1 only
  for (const n of rounds) {
    if (!(n > 1)) continue;
    const cur = sidesByRound.get(n);
    if (!cur || cur.size === 0) continue;
    for (const [steam, side] of base) {
      const now = cur.get(steam);
      if (now !== undefined && side !== '' && now !== '' && now !== side) {
        set.add(n); // the first round whose stored sides differ from round 1 IS half_length + 1
        return set;
      }
    }
  }
  return set;
}

// separatorAfter — THE one round-ribbon separator rule (RoundStrip's
// `.round-split` marker): true for the counted round a separator
// FOLLOWS. Cadence — after 12 (MR12 halftime: regulation halves are
// rounds 1-12 | 13-24), after 24 (regulation's end / the OT boundary),
// then every 3 counted rounds (OT is MR3: … | 25 26 27 | 28 29 30 |
// 31 32 33 | …), i.e. 12, 24, 27, 30, 33, …. Round numbering stays
// dense 1..N through OT (extract's renumber never resets per half —
// see the cross-layer twin note above), so the argument is the
// counted-round NUMBER itself; knife/warmup negatives are never
// separators (callers gate on isCounted first).
//
// Companion rule kept OUT of this predicate on purpose: whether a marker
// actually RENDERS depends on the visible row list (counted-gating and
// trailing suppression) — that composition is separatorFlags below.
//
// Display convention, not side parity: the real side switches fall at
// 12, 27, 30, … (no switch at OT start — teams keep regulation sides
// for rounds 25-27); the marker after 24 marks the regulation/OT
// boundary instead. The cadence (12, 24, 27, 30, …) is, however,
// exactly the MONEY-RESET series — moneyResetIndexes below delegates
// to this predicate rather than re-spelling the numbers. See CS2.md
// "MR12 regulation + MR3 overtime" and "Money resets".
export function separatorAfter(countedRoundNumber) {
  const n = Number(countedRoundNumber);
  if (!Number.isFinite(n)) return false;
  if (n === 12) return true; // MR12 halftime
  return n >= 24 && (n - 24) % 3 === 0; // regulation end + OT's 3-round halves
}

// moneyResetIndexes — the counted-round indexes (0-based) where the
// game SETS every player's cash again, so money does NOT carry across
// them (CS2.md "Money resets", with the sources):
//
//   - 12  — round 13, the first round of regulation half 2 ($800; the
//           loss-bonus counter resets too — the second pistol round)
//   - 24 + 3j (24, 27, 30, 33, …) — the first round of EVERY 3-round
//           OT sub-half ($10,000; mp_overtime_startmoney's "each
//           overtime half" — an MR3 block is two such halves)
//
// so the reset series is 12, 24, 27, 30, … — exactly separatorAfter's
// cadence above (the ribbon markers already sit ON money-reset
// boundaries: the marker after 24 is the regulation/OT money reset,
// not only a display convention), which is why this delegates to it
// instead of re-spelling 12/24/27/… — one spelling, one source; the
// pinned cadence tests (rounds.test.js) fail if either side ever
// drifts.
// Boundaries outside (0, n) are dropped, the identical rule to
// sideparity.flipIndexes — a match ending exactly on a boundary starts
// no new money era (n = 12 or n = 24 never yields that index).
//
// The side-switch series (flipIndexes: 12, 27, 30, …) is a strict
// SUBSET of this one — every color-change boundary is also a money
// reset, the reset at 24 the one boundary with no switch (pinned in
// rounds.test.js) — which is what lets EconCurve give each money-reset
// segment exactly one side color.
//
// For dense counted numbering a reset at index i sits after counted
// round i (index i-1), hence the round-number argument below. FE-only
// today: a future Go consumer moves this to internal/rules with the
// cross-language twin discipline (AGENTS.md), never a second cadence.
export function moneyResetIndexes(counted) {
  const n = Number.isFinite(counted) ? Math.trunc(counted) : 0;
  const out = [];
  for (let i = 1; i < n; i++) {
    if (separatorAfter(i)) out.push(i);
  }
  return out;
}

// separatorFlags — THE separator GATING over one rendered round list: an
// array aligned index-for-index with `rows`, true where a separator
// FOLLOWS that row. It composes the cadence above (separatorAfter) with
// the two render-time rules that depend on the visible list — the
// semantics that used to live inline in RoundStrip.svelte:
//
//   - counted-gating: only a counted row can carry a separator, counted
//     by its ORDINAL among the counted rows of this list (legacy
//     negative knife/warmup rows never increment the counter, so
//     rendering them — every row renders now, the visibility pref is
//     dead — can never shift a marker);
//   - trailing suppression: the LAST counted row never carries one (the
//     boundary needs at least one more counted round after it), so a
//     match ending exactly on 12/24/27/30/33 gets no dangling marker.
//
// Consumers: RoundStrip renders its `.round-split` span right after a
// flagged cell; the Rounds and Economy tables put a class on the
// FOLLOWING data row (row i reads flags[i - 1] → `.split-before` in
// style.css), which is the same rule seen from the other side — the
// trailing case is covered here, and in a table the follower simply
// cannot exist past the last row. Non-array input reads as [].
export function separatorFlags(rows) {
  const list = Array.isArray(rows) ? rows : [];
  const countedTotal = list.filter(isCounted).length;
  let seen = 0;
  return list.map((r) =>
    isCounted(r) ? ++seen < countedTotal && separatorAfter(seen) : false,
  );
}

// roundIndexLabel renders a round's DISPLAY label: counted rounds show
// their number ("12"); a LEGACY negative ingest index (extract's old
// renumber — only a pre-reprocess match still carries one) shows a
// single letter — "-2" is the knife round ("K"), every other negative
// index is a warmup ("W"). The round ROW's warmup/pregame flags used to
// pick the letter when present; those fields died with the discard (no
// read ever delivers them), so the number rule is the whole rule — a
// label is never the raw negative number. Used by the Match ribbon
// (RoundStrip) and the Replay landmark feed's round column.
export function roundIndexLabel(r) {
  if (r && typeof r === 'object') return roundIndexLabel(r.number);
  if (r == null || r === '') return '';
  const n = Number(r);
  if (!Number.isFinite(n)) return '';
  if (n >= 1) return String(n);
  return n === -2 ? 'K' : 'W';
}

// roundsByNumber — the round number → round row lookup over a GetRounds
// array (the counted-round index every number-keyed lookup reads). Rows
// without a finite number are skipped.
export function roundsByNumber(rounds) {
  const byNumber = new Map();
  for (const r of rounds || []) {
    if (r && Number.isFinite(r.number)) byNumber.set(r.number, r);
  }
  return byNumber;
}

// roundAtTick — THE round a tick falls in: the entry with the latest start
// tick at/before `tick` (a round owns every tick from its first tick up to
// the next round's first; a round's win does not end it). `start` maps an
// entry to its start tick — GetRounds rows use startTick (the default),
// round_start landmark rows pass (s) => s.tick. Ties go to the later entry.
// Null before the first round or when no entry has a finite start.
export function roundAtTick(rounds, tick, start = (r) => r && r.startTick) {
  let hit = null;
  let hitStart = -Infinity;
  for (const r of rounds || []) {
    const s = start(r);
    if (Number.isFinite(s) && s <= tick && s >= hitStart) {
      hit = r;
      hitStart = s;
    }
  }
  return hit;
}

// roundStartTick resolves a round NUMBER to its start tick — the time a
// "jump to round N" link targets: the outside-replay watch links stamp it
// as ?tick= themselves (Combat's round chips, Economy's stat-card drill —
// both build the URL with nav.replayHash) — nav.entrySeekTick reads ?tick=
// alone, never the round scope — and it is also what Replay's round
// ribbon resolves through. The
// GetRounds rows carry the number/startTick pair; a missing round or a
// row without a usable start tick returns null so callers keep their
// current position — a round link must never fall back to the first
// frame or a guessed time (a null stamp drops the tick from buildHash
// and the link makes no promise).
export function roundStartTick(rounds, number) {
  const n = Number(number);
  const r = (rounds || []).find((x) => x && x.number === n);
  return r && Number.isFinite(r.startTick) ? r.startTick : null;
}

// roundEndTick resolves a round NUMBER to its WIN tick: the tick the round
// was won (its round_end row, the GetRounds endTick). The win is an event
// inside the round, not where the round stops — the C4, the kits, the death
// markers and the rest of the round run on to the next round's start. A
// play-the-round bound is roundPlayRange, never this. Same never-a-guess
// contract as roundStartTick: null when the round or its win tick is unknown.
export function roundEndTick(rounds, number) {
  const n = Number(number);
  const r = (rounds || []).find((x) => x && x.number === n);
  return r && Number.isFinite(r.endTick) ? r.endTick : null;
}

// roundPlayRange — the replay range of a whole round, the bounds every
// "play this round" button loops: from its start tick to the tick BEFORE
// the next round's start, so the freeze, the round's end and the dead
// time up to the next round are all inside the loop. The next round is
// the one with the lowest start tick above this round's, whatever its
// kind (knife, warmup and legacy rows carry their own start ticks and
// are ordered by them, not by number). The last round has no next start:
// its `to` is LAST_TICK (-1), "to the demo's last tick", whatever its end
// tick says — the replay resolves it, the views never see a tick there.
// Returns { from, to }, or null when the round or its start is unknown —
// callers then stamp no tick and no loop, never a guess.
export function roundPlayRange(rounds, number) {
  const n = Number(number);
  const list = rounds || [];
  const r = list.find((x) => x && x.number === n);
  if (!r || !Number.isFinite(r.startTick)) return null;
  let next = null;
  for (const x of list) {
    if (!x || !Number.isFinite(x.startTick) || x.startTick <= r.startTick) continue;
    if (next == null || x.startTick < next) next = x.startTick;
  }
  if (next != null) return { from: r.startTick, to: next - 1 };
  return { from: r.startTick, to: LAST_TICK };
}

// usableWindow — the ONE usable-window predicate: the {start, end}
// bounds a round row contributes, or null when the row cannot say a
// real one (the warmup row ships start/freezeEnd 0 → fe ≤ start, a
// corrupt row may ship freezeEnd ≤ start, a junk row a non-finite
// tick) — never a guessed window. Both window readers derive from it:
// freezeWindowAt (the per-tick lookup) and freezeWindows (the list
// seekTargetTick walks), so the seek arithmetic can never disagree
// with the playback snap about which rows carry a window.
function usableWindow(r) {
  if (!r || !Number.isFinite(r.startTick)) return null;
  const fe = r.freezeEndTick;
  if (!Number.isFinite(fe) || fe <= r.startTick) return null;
  return { start: r.startTick, end: fe };
}

// freezeWindowAt — the ONE freeze WINDOW: the {start, end} bounds of the
// round whose freeze contains `tick` (start ≤ tick < freezeEndTick, a
// half-open window), or null when no round has a usable one. The window
// is exactly the rule inFreezeTime reports on — this is its canonical
// home, so both can never disagree. A row without a real window yields
// null rather than guessing (usableWindow above), so callers skip (or
// silence) nothing they do not actually know. Rounds arrive
// number-ordered (= start-tick-ordered), but the scan tolerates any
// order by taking the LAST row whose start reaches tick.
//
// Consumers: inFreezeTime (the freeze-phase predicate behind bullets.js
// / sfx.js), the replay engine's auto-skip of the pre-round freeze
// (skipFreeze jumps playhead → freezeEndTick, the first-action tick),
// and seekTargetTick (the freeze-zero seek step, below).
export function freezeWindowAt(rounds, tick) {
  if (!Number.isFinite(tick)) return null;
  let best = null;
  for (const r of rounds || []) {
    if (!r || !Number.isFinite(r.startTick) || r.startTick > tick) continue;
    if (!best || r.startTick > best.startTick) best = r;
  }
  if (!best) return null;
  const w = usableWindow(best);
  if (!w || tick >= w.end) return null;
  return w;
}

// freezeWindows — every usable window of `rounds` as a DISJOINT list,
// ascending by start: the walk list seekTargetTick (below) uses. Same
// predicate as freezeWindowAt (usableWindow above), so a tick outside
// this list is provably outside every window the playback snap can
// fire on (freezeWindowAt's non-null answer always comes from a row
// this list carries). Real rows are number-ordered = start-ordered and
// a round's freeze ends before the next round starts (the round-over
// gap is NOT a window), so data is already disjoint; overlapping
// corrupt rows are MERGED — never dropped — so "the seek never lands
// inside a window" stays structural. A merge can only over-skip
// (contract MORE time to zero), which is the safe side: the playback
// snap never fires where this list says freeze.
export function freezeWindows(rounds) {
  const out = [];
  for (const r of rounds || []) {
    const w = usableWindow(r);
    if (w) out.push(w);
  }
  out.sort((a, b) => a.start - b.start);
  const merged = [];
  for (const w of out) {
    const last = merged[merged.length - 1];
    if (last && w.start < last.end) {
      if (w.end > last.end) last.end = w.end;
    } else {
      merged.push({ start: w.start, end: w.end });
    }
  }
  return merged;
}

// seekTargetTick — the ONE freeze-zero seek step: where a ±delta seek
// lands when skip-freeze is armed (the ±15 s transport buttons'
// arithmetic). Freeze windows are 0-LENGTH for the budget — the
// interceding freeze time counts as 0 — so |delta| consumes only LIVE
// time and the result never sits inside a usable window [start, end):
// landing there would let loop()'s playback snap fire right after the
// seek (the old bug: a backward ±15 s landed in the freeze and was
// instantly bumped forward to its end, a forward one overshot).
//
// Backward (delta < 0) walks the windows DOWN from fromTick: a window
// the position sits at/inside is exited downward at 0 cost, a window
// below is crossed (start…end contracted to a point) at 0 cost, and
// the budget spends only in the gaps between windows. Forward (delta >
// 0) mirrors it: exit/cross UPWARD. Two boundary facts fall out of
// gap < rem being required to cross: backward rem stays > 0 past every
// window START, so a result can never sit exactly on one; a stop
// lands ≥ a window END (half-open — freezeWindowAt(end) === null, the
// safe side), and the forward mirror stops strictly BEFORE a start or
// lands on the END when gap == rem exactly. Empty/absent rounds (or
// no usable window nearby) degrade to plain from + delta; clamping to
// the stream stays seekTick's job — a negative (or overshooting)
// target is returned as-is.
export function seekTargetTick(rounds, fromTick, delta) {
  if (!Number.isFinite(fromTick) || !Number.isFinite(delta) || delta === 0) {
    return fromTick + delta;
  }
  return walkLiveTicks(freezeWindows(rounds), fromTick, delta);
}

// loopAroundSkippingFreeze — the quick loop's window around `tick` with
// skip-freeze ON: `halfTicks` of LIVE time on each side of the playhead,
// so the window always spans 2×halfTicks of live play. Freeze windows
// are zero-length (the same rule seekTargetTick uses), and the backward
// side never reaches past the live start of the round the playhead is in
// (its freeze end — the previous round's play is not this round's), so
// backward distance that cannot be spent is added to the forward side,
// and forward distance that cannot be spent (the stream's last tick,
// `lastTick`) is added to the backward side. A playhead inside a freeze
// is first moved to that freeze's end (the live start it would land on).
// Owner example: the playhead on the first live tick of a round gets
// [start, start + 2×halfTicks] of that round, not a window shoved back
// into the freeze. Returns { from, to } in ticks (to is inclusive of
// the forward budget; the caller clamps to frames as before).
export function loopAroundSkippingFreeze(rounds, tick, halfTicks, lastTick = Infinity) {
  if (!Number.isFinite(tick) || !Number.isFinite(halfTicks) || halfTicks <= 0) {
    return { from: tick, to: tick };
  }
  const wins = freezeWindows(rounds);
  // The live floor: the end of the latest window starting at/before tick
  // (this round's live start), or 0 when no round precedes the playhead.
  let floor = 0;
  let at = tick;
  for (const w of wins) {
    if (w.start > tick) break;
    if (tick < w.end) at = w.end; // inside a freeze: the live start it lands on
    floor = w.end;
  }
  // Live ticks between a and b (a ≤ b): the span less any freeze overlap.
  const live = (a, b) => {
    if (!(b > a)) return 0;
    let frozen = 0;
    for (const w of wins) {
      if (w.end <= a) continue;
      if (w.start >= b) break;
      frozen += Math.min(b, w.end) - Math.max(a, w.start);
    }
    return b - a - frozen;
  };
  const total = 2 * halfTicks;
  const availBack = live(Math.min(floor, at), at);
  const availFwd = Number.isFinite(lastTick) ? live(at, Math.max(at, lastTick)) : Infinity;
  // Split the total: backward takes up to half (what is spendable), forward
  // takes what it can, and backward absorbs any forward shortfall (the
  // stream end) — never more than its own spendable distance.
  let back = Math.min(halfTicks, availBack);
  let fwd = Math.min(total - back, availFwd);
  back = Math.min(total - fwd, availBack);
  const from = walkLiveTicks(wins, at, -back);
  const to = walkLiveTicks(wins, at, fwd);
  return { from, to };
}

// walkLiveTicks — the ONE freeze-zero walk over a merged window list
// (freezeWindows output): seekTargetTick and loopAroundSkippingFreeze both
// spend their budget through it, so the two can never disagree.
function walkLiveTicks(wins, fromTick, delta) {
  if (delta === 0) return fromTick;
  if (delta < 0) {
    let rem = -delta;
    let pos = fromTick;
    for (let i = wins.length - 1; i >= 0; i--) {
      const w = wins[i];
      if (w.start >= pos) continue; // wholly at/above — not below
      if (w.end >= pos) {
        pos = w.start; // at/inside: exit downward, 0 cost
        continue;
      }
      const gap = pos - w.end;
      if (gap >= rem) {
        pos -= rem; // stops in live play (≥ w.end — outside)
        return pos;
      }
      rem -= gap; // cross the window at 0 cost
      pos = w.start;
    }
    return pos - rem;
  }
  let rem = delta;
  let pos = fromTick;
  for (const w of wins) {
    if (w.end <= pos) continue; // wholly at/below — not ahead
    if (w.start <= pos) {
      pos = w.end; // at/inside: exit upward, 0 cost
      continue;
    }
    const gap = w.start - pos;
    if (gap > rem) {
      pos += rem; // stops in live play (< w.start — outside)
      return pos;
    }
    rem -= gap; // cross at 0 cost; gap == rem → land on w.end with rem 0
    pos = w.end;
  }
  return pos + rem;
}

// inFreezeTime — the ONE freeze-phase predicate: true while `tick` sits
// inside a round's FREEZE time (round start ≤ tick < freezeEndTick).
// Freeze is where the game forbids firing, so no gun sound, no utility
// sound and no tracer may play there (replay/bullets.js filters bullets
// with it; replay/sfx.js gates utility/knife cues with it). The usable-
// window rule is freezeWindowAt's (above) — the HUD round clock's honest
// fallback (renderer.js roundClockLine) reports false rather than
// guessing, so a row without a real window never silences anything.
export function inFreezeTime(rounds, tick) {
  return freezeWindowAt(rounds, tick) !== null;
}

// scoreThrough — the ONE scoreline-at-a-round aggregate: cumulative counted-round WINS by TEAM
// through `roundNumber` inclusive, as { ct, t } where ct is the team that FINISHED on CT and t the
// team that finished on T (the lib/teams.js key). A round is won by the team that played the
// winning side in that round (winnerTeamKey, through the match's side switches), never by the
// side: after the halftime swap a side's wins belong to the other team. Rounds are numbered in
// time order, so "number <= round" is "through this round"; isCounted keeps legacy negative rows'
// wins out of the scoreline, and unknown winners (winner === "") count for neither team.
// sideSwitches is the match's side_switches; pass the match's value, since 0 reads every round as
// on its starting side. The replay is the remaining caller (Replay's HUD score passes the last round
// that ENDED at the playhead, so a mid-round readout never shows a result the round has not produced
// yet). Every other surface reads the stored match_round_score (roundScoreAt, roundScoreLabel). Pure view aggregate over
// already-fetched rows: the stored form is the match_round_score metric; see AGENTS.md
// "View-level aggregates".
export function scoreThrough(rounds, roundNumber, sideSwitches) {
  const n = Number(roundNumber);
  let ct = 0;
  let t = 0;
  for (const r of rounds || []) {
    if (!isCounted(r) || !Number.isFinite(n) || r.number > n) continue;
    const team = winnerTeamKey(rounds, sideSwitches, r.number, r.winner);
    if (team === 'ct') ct++;
    else if (team === 't') t++;
  }
  return { ct, t };
}

// roundScoreAt is the running team score through a round, read from the stored match_round_score
// metric's rows ({subject, dim, value}: subject 'ct' | 't', dim = round number). { ct, t } when both
// teams have a stored value for that round, null otherwise (pending, failed, or no data): a missing
// score is never 0-0.
export function roundScoreAt(scoreRows, roundNumber) {
  const dim = String(roundNumber && typeof roundNumber === 'object' ? roundNumber.number : roundNumber);
  let ct = null;
  let t = null;
  for (const r of scoreRows || []) {
    if (r.dim !== dim) continue;
    if (r.subject === 'ct') ct = r.value;
    else if (r.subject === 't') t = r.value;
  }
  if (!Number.isFinite(Number(ct)) || ct === null || !Number.isFinite(Number(t)) || t === null) return null;
  return { ct: Number(ct), t: Number(t) };
}

// roundScoreLabel — THE round-option label for a round <select>: the canonical ``RD<n> | <ct>-<t>``
// spelling every round picker renders (Utility's throw log, Combat's kill tags filter, Heatmaps' round
// ranges). Composed from roundIndexLabel (the display label: counted numbers, W/K for a legacy
// negative row) and the team score the caller read through roundScoreAt. ct is the team that finished
// CT, t the team that finished T. A null score (pending or missing) labels the round with a dash, never
// 0-0.
export function roundScoreLabel(number, score) {
  const n = number && typeof number === 'object' ? number.number : number;
  const label = `RD${roundIndexLabel(n)}`;
  return score ? `${label} | ${score.ct}-${score.t}` : `${label} | \u2014`;
}
