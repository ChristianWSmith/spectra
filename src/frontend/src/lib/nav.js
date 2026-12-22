// Player-profile navigation helpers, shared by every view that links a
// name/chip to #/player/:steamid. One Steam-id test, one navigation.
import { buildHash, matchTabSlug, parseHash } from './router.js';
import { serializeLandmarkFilter } from './replay/landmarks.js';

// isSteam reports whether a name/id field holds a 17-digit Steam id
// (bots, empty and malformed names are not linkable).
export function isSteam(s) {
  return /^\d{17}$/.test(s || '');
}

// openProfile navigates to the player profile, but only for a well-formed
// Steam id — call sites with their own event handling (stopPropagation
// rows) keep a thin local wrapper around this.
export function openProfile(nav, steam) {
  if (isSteam(steam)) nav(`/player/${steam}`);
}

// replayHash builds the canonical #/replay/:id URL for a contextual
// entry point into THE event browser: a partial landmark filter (the
// defaults fill every gap — serializeLandmarkFilter only emits non-
// default keys) plus the entry context extras. The round scope in that
// filter (roundFrom/roundTo) is FEED state only — it never positions
// the replay (nav.entrySeekTick reads ?tick= alone); a link that means
// to JUMP stamps `tick` BESIDE the scope (roundStartTick at the
// watch/drill call sites):
//   tick   — initial replay position: the where-to-jump instruction —
//            UNLESS a `loop` accompanies it: a seed carrying BOTH lands
//            at the LOOP'S start (owner ruling 2026-11-18 — Replay's
//            two appliers, startEngine and the keep-alive seed watcher,
//            seek seed.loop.from whenever the seed carries a loop, and
//            seed.seek only when it does not; a loop-only seed seeks
//            nothing). Winner-take-all among position sources,
//            applied on entry and re-applied only for a distinct value
//            while the keep-alive instance lives.
//   loop   — initial loop range "<fromTick>,<toTick>" (ticks; the comma
//            stays raw in buildHash). ENTRY-ONLY: Replay applies it on
//            entry (nav.entryLoopRange → engine bounds + arm), re-arms
//            only a DISTINCT range while the keep-alive instance lives
//            (nav.entrySeedPlan), and drops it from the URL as soon as
//            the user edits a bound, so the URL keeps mirroring the
//            engine's loop state. When it accompanies `tick`, its
//            START is where playback lands (see `tick` above).
//   sel    — selected landmark key (e:123 / c:4 / g:9)
//   back   — origin path for the return trip ("match/5/rounds",
//            "compare/5?rounds=3,5", …) — rendered as-is by buildHash
// One navigation system: every event drill-down lands in Replay —
// normally as a SEEK (?tick=, usually + ?loop=, empty filter), and for
// the accepted filter-arrival exception (Heatmaps' region drill) with
// its scope intact.
export function replayHash(matchId, filter, extras) {
  return buildHash(`/replay/${matchId}`, {
    ...serializeLandmarkFilter(filter || {}),
    ...(extras || {}),
  });
}

// expandReplayHash — THE mini-player expand path (the keep-alive's one
// canonical way back into Replay; App.svelte calls it for BOTH expand
// triggers: the dock panel's click and Match's header "Watch replay"
// while the instance is alive). It takes the CAPTURED replay hash —
// whatever the user last had open (filter/scope, ?loop=/?sel= entry
// params, all preserved) — and rewrites its ?back= origin to the LATEST
// match path (keepalive.backOrigin), so the return trip out of the
// expanded replay (the topbar's Minimize cell, and Close before its
// teardown) lands on the tab the user was actually on instead of the
// entry-time origin. It also DROPS a stale ?tick=: the playhead lives
// in the running engine (the instance was never unmounted), so the
// captured tick is a consumed promise — re-applying it would yank the
// playhead back on every expand — and clearing it resets the seed
// baseline, so clicking the SAME watch link again re-seeks (the
// repeat-click wart). ?loop= / ?sel= / the filter params stay as they
// are (the loop promise re-arms only when distinct; sel/filter carry
// live state). The fresh-entry builder stays replayHash above (it must
// never be used here: a same-id navigation keeps the instance, but a
// re-minted query would drop the live state). A hash that does not
// parse to a replay route is handed back unchanged — never minted into
// a wrong replay URL. A missing/empty backPath DROPS a stale ?back=
// rather than keeping an origin the user has left.
export function expandReplayHash(replayHashValue, backPath) {
  const route = parseHash(replayHashValue || '');
  if (route.name !== 'replay' || route.id == null) return replayHashValue;
  const q = { ...(route.query || {}) };
  delete q.tick; // consumed — the engine owns the playhead now
  if (backPath) q.back = backPath;
  else delete q.back;
  return buildHash(`/replay/${route.id}`, q);
}

// THE WATCH-LOOP CATEGORIES — the owner's rule for every "watch this
// thing in the replay" button; these three stampers are THE ways a link
// states its loop:
//   round-level   — the round IS the sequence: ?loop= is the round's play
//                   range (rounds.roundPlayRange: its start tick to the
//                   tick before the next round's start — freeze and the
//                   dead time after the end included; the last round ends
//                   at LAST_TICK, the demo's last tick). Padding it by the loop length
//                   would bleed into the previous round, so the range is
//                   the right bound. Sites: the Economy and Match round
//                   rows' "Watch round" (and the row click).
//   long event    — first-occurrence −loop → last-occurrence +loop (a
//                   clutch, an kill tag sequence): entryLoopSpanAround
//                   below.
//   singular event — the event tick ±loop (a kill, a nade throw, a bomb
//                   event, a damage event): entryLoopAround below.
// The loop LENGTH in the last two categories is LOOP_SECS below — never the engine's
// own toggleLoop default, which belongs to a different feature (record
// clip).
// No loop at all: filter/nav-only entries (Heatmaps' region drill, player
// rows with no tick) and fresh entries
// (Match's header "Watch replay") stamp no ?loop= — they navigate, they
// do not seek-with-loop.
//
// entryLoopSpan stamps the ?loop= extra for a RANGE link (the closing
// half of the replayHash contract above): "<fromTick>,<toTick>" — the
// ROUND-LEVEL stamper (the caller states the round's own bounds exactly;
// an unknown bound yields undefined rather than a guess) and the closing
// half of the long-event pair (callers that need the loop-length padding
// use entryLoopSpanAround). Bounds that cannot be stated exactly — absent
// (null/"" — Number(null) would silently read 0), non-finite, negative
// or inverted (from > to) — yield undefined, which buildHash drops: a
// link never promises a loop it cannot state (the seek still happens on
// its own). toTick === LAST_TICK is a legal end: "to the demo's last tick".
export function entryLoopSpan(fromTick, toTick) {
  const from = asTick(fromTick);
  const to = asTick(toTick);
  if (!Number.isFinite(from) || !Number.isFinite(to) || from < 0) return undefined;
  if (to !== LAST_TICK && (to < 0 || from > to)) return undefined;
  return `${from},${to}`;
}

// asTick reads a link-site tick strictly: null/undefined/"" are ABSENT
// (never the 0 Number(null)/Number("") would coerce them to) and
// anything non-numeric is NaN — both resolve to "no promise".
export function asTick(v) {
  return v == null || v === '' ? NaN : Number(v);
}

// LAST_TICK — the loop END that means "the demo's last tick" (?loop=FROM,-1).
// Legal only as a loop's end; the replay resolves it where the demo's last
// tick is known (engine.setLoopTicks), so it never reaches a loop bound, a
// label or the URL as a tick.
export const LAST_TICK = -1;

// LOOP_SECS — THE loop length in SECONDS: the width an event-level ?loop=
// anchor pads around its tick, and the width of the replay's ±skip and
// quick-range loop. One constant, no user setting.
export const LOOP_SECS = 5;

// entryLoopAround stamps the ?loop= extra for an EVENT link — the
// SINGULAR-EVENT category: ±LOOP_SECS around the event tick at the match tick rate,
// floored at 0 — a negative bound is never legal and is the ONLY clamp
// (the range may legitimately run past the round's edge; it is never
// reshaped to it).
export function entryLoopAround(tick, tickRate) {
  const t = asTick(tick);
  if (!Number.isFinite(t) || t < 0) return undefined;
  // No stored tick rate: the window cannot be stated in ticks, so no loop (never a guessed rate).
  if (!(Number(tickRate) > 0)) return undefined;
  const half = Math.round(LOOP_SECS * Number(tickRate));
  return entryLoopSpan(Math.max(0, Math.round(t - half)), Math.round(t + half));
}

// entryLoopSpanAround stamps the ?loop= extra for a LONG event — the
// owner's rule shape: LOOP_SECS before the first [occurrence] … to
// LOOP_SECS after the last [occurrence] of the sequence (a clutch, an
// kill tag sequence), the same width as entryLoopAround: ±half padded onto BOTH
// ends of the occurrence span [firstTick, lastTick] — first − half →
// last + half — at the match tick rate, floored at 0 like entryLoopAround.
// Either bound unstatable (absent/non-finite/negative) or an inverted
// span (first > last) yields undefined — same never-a-promise contract as
// entryLoopSpan. A single-occurrence span (first === last) is legal and
// degenerates to the singular-event anchor of that same width.
export function entryLoopSpanAround(firstTick, lastTick, tickRate) {
  const first = asTick(firstTick);
  const last = asTick(lastTick);
  if (!Number.isFinite(first) || !Number.isFinite(last) || first < 0 || last < 0 || first > last) {
    return undefined;
  }
  if (!(Number(tickRate) > 0)) return undefined;
  const half = Math.round(LOOP_SECS * Number(tickRate));
  return entryLoopSpan(Math.max(0, Math.round(first - half)), Math.round(last + half));
}

// entrySeekTick resolves the INITIAL TIME TARGET of a Replay entry URL —
// the counterpart to replayHash: the one place a link's time promise
// becomes a tick (startEngine applies it once per fresh load, and the
// keep-alive's seed watcher re-applies a DISTINCT resolution while the
// instance lives — entry-once PER DISTINCT SEED: identical-value
// in-session churn keeps the playback position, a no-promise rewrite
// never seeks). PARAMETER SEPARATION is the contract: ?tick= is the
// where-to-jump instruction — ?roundFrom=?roundTo= are FEED
// FILTER state ("what to show") and never a position, at mount or
// mid-session — with ONE joint landing rule recorded here (owner
// ruling 2026-11-18): when ?loop= ACCOMPANIES ?tick=, the appliers in
// Replay (startEngine + the keep-alive seed watcher) seek the LOOP'S
// START instead — this resolver still resolves the tick itself, and
// the resolvers below stay mutually independent; only the APPLY step
// reads the pair:
//   1. ?tick=  — an exact tick link (event/round-start "watch" buttons)
//               wins as-is when it names a real non-negative tick —
//               0 included (an explicit first-frame target must not be
//               reinterpreted as "no promise"; a round-1 start link
//               stamps that round's startTick, not 0 — since the
//               pre-pistol sanitization gate the stream starts at round
//               1, and an out-of-range ?tick= simply clamps) — unless
//               a loop accompanies it, in which case the landing is the
//               loop's start (a round-level loop starts at the round's
//               own startTick, so those links land exactly where they
//               always did);
//   2. else null — the URL makes NO time promise, so there is nothing
//               to resolve here: Replay applies the user's DEFAULT
//               start position (the first counted round's start — the
//               knife/warmup display pref that used to pick between it
//               and frame 0 died with the discard).
//               Returning null instead of 0 keeps "no promise"
//               distinguishable from an explicit first-frame target,
//               which is the whole point of the load-time default —
//               and it is why a scope-only URL (a saved/bookmarked
//               filter, a deep link) lands at that default while its
//               filter still applies. Watch links from OUTSIDE the
//               replay (the Rounds tab's watch-round ▶, Combat's
//               kill tag/clutch ▶, Utility's ▶, Economy's stat-card
//               drill) stamp
//               ?tick= EXPLICITLY and never carry a landmark filter —
//               outside the replay, buttons seek, never filter; a
//               malformed ?tick= (non-numeric, negative) is not a
//               promise either — it resolves to null, never to a guess.
// The loop range is a SEPARATE promise resolved by entryLoopRange below
// — neither resolver reads the other's params. `rounds` no longer feeds
// this half at all; it stays in entrySeed's signature for the loop
// half's span gate alone.
export function entrySeekTick(query) {
  const q = query || {};
  // ?tick= is explicit whenever it names a real non-negative tick —
  // 0 included (an explicit first-frame target must not be
  // reinterpreted as "no promise"; a round-1 start link stamps that
  // round's startTick, not 0 — the stream starts at round 1 since the
  // pre-pistol sanitization gate, and an out-of-range tick clamps).
  if (q.tick != null && q.tick !== '') {
    const tick = Number(q.tick);
    if (Number.isFinite(tick) && tick >= 0) return tick;
  }
  return null;
}

// entryLoopRange resolves the ENTRY-ONLY ?loop= range of a Replay URL —
// the counterpart of the loop extras entryLoopSpan / entryLoopAround
// stamp and the second, independent promise of an entry link (beside
// entrySeekTick above): "<fromTick>,<toTick>" (the comma stays raw in
// buildHash) → { from, to }, or null when the URL makes NO usable loop
// promise. Never guesses — each of these resolves to null:
//   - absent / empty / a value that is not exactly two comma-separated
//     numbers (including an empty half: "1," / ",1" / "1,2,3" / "x,9"),
//   - a non-finite or negative bound (LAST_TICK is the one negative
//     legal, as the END only), or an inverted range (from > to),
//   - "an unknown round": when the round list is loaded and knows its
//     own tick span, a range lying ENTIRELY outside it names no known
//     round and is not a promise (roundSpan returns null when there is
//     no span to check against — then the explicit finite bounds stand
//     on their own). An open end (LAST_TICK) checks only its start.
// Independent of entrySeekTick: ?tick= never reads ?loop= to decide
// WHAT it loops over (the round scope is feed-filter state and never a
// position) — the resolvers stay mutually independent; what they do
// TOGETHER is the appliers' rule in Replay: with both promises present,
// the loop's START is the landing (nav.replayHash's `tick`/`loop`
// contract above states it for link authors).
// Replay applies the resolved range in startEngine (bounds, then arm)
// and the keep-alive's seed watcher re-arms only a DISTINCT range
// (entrySeedPlan below) — identical-value in-session query churn can
// neither re-apply nor cancel it.
export function entryLoopRange(query, rounds) {
  const raw = query == null ? null : query.loop;
  if (raw == null || raw === '') return null;
  const parts = String(raw).split(',');
  if (parts.length !== 2 || parts.some((p) => p.trim() === '')) return null;
  const nums = parts.map((p) => Number(p.trim()));
  if (nums.some((n) => !Number.isFinite(n))) return null;
  const [from, to] = nums;
  if (from < 0 || (to < 0 && to !== LAST_TICK) || (to !== LAST_TICK && from > to)) return null;
  const span = roundSpan(rounds);
  if (span && ((to !== LAST_TICK && to < span.first) || from > span.last)) return null;
  return { from, to };
}

// roundSpan is the loaded rounds' tick span [first start, last end] —
// the stretch of the demo the round rows actually cover. Rows without a
// usable end tick contribute their start (an open row still begins
// where it begins); when NO row has a usable start tick there is no
// span to check against and null disables the gate above.
function roundSpan(rounds) {
  let first = null;
  let last = null;
  for (const r of rounds || []) {
    if (!r || !Number.isFinite(r.startTick)) continue;
    if (first == null || r.startTick < first) first = r.startTick;
    const end = Number.isFinite(r.endTick) ? r.endTick : r.startTick;
    if (last == null || end > last) last = end;
  }
  return first == null ? null : { first, last };
}

// entrySeed — THE resolved entry seed of a Replay URL: the two
// independent promises above resolved TOGETHER → { seek: number|null,
// loop: {from,to}|null } (rounds feed ONLY the loop half's span gate —
// the seek half reads ?tick= alone). One bundle, ONE resolution source
// for both apply paths in Replay — startEngine's fresh-mount block and
// the keep-alive's seed watcher: neither may resolve on its own, or the
// two could disagree about what the URL promised. Each half keeps its
// own resolver's contract: seek is null when the URL carries no valid
// ?tick= (the round scope never seeks — a scope-only URL resolves null
// and lands at the pref-aware default, filter intact), loop null when
// it states no usable range. APPLY-time joint rule (owner ruling
// 2026-11-18): when BOTH halves resolve, the landing is loop.from —
// the loop's start — never the seek tick (a copied URL's `tick` then
// names the event, not the landing; ?tick= is the consumed entry
// promise and this pair of resolvers is the documented contract).
export function entrySeed(query, rounds) {
  return { seek: entrySeekTick(query), loop: entryLoopRange(query, rounds) };
}

// entrySeedPlan — THE distinct-seed rule of the replay keep-alive
// ("entry-once per load" became "entry-once per DISTINCT seed"): given
// the last-applied seed and a freshly resolved one, what does the
// engine still owe? Both flags are false — nothing is applied — unless
// at least one NON-NULL component resolves to a value the last-applied
// seed does not carry. Distinctness is by VALUE (the seek tick; the
// loop's from/to pair), never object identity, so a fresh query object
// carrying the same seed — a filter edit that keeps ?tick=/?loop=, an
// expandReplayHash round trip, a ?back= rewrite — applies NOTHING.
// A null component is "no promise": it never seeks, never arms and
// never disarms (absence clears nothing — the Loop toggle, Replay's
// range-edit rule and the engine's own cancelLoopIfOutside own every
// removal), so dropping ?loop= while ?tick= is unchanged (a bound edit)
// is NOT a new seed and can never yank the playhead back.
// When something IS distinct, the WHOLE current promise applies: both
// flags then mirror the non-null halves of `next`, in startEngine's
// entry order (seek first — a seek landing outside an armed range
// cancels it, engine.js cancelLoopIfOutside — then loop bounds + arm),
// the seek TARGET being loop.from when the seed carries a loop (the
// loop-start landing rule, nav.entrySeed above) so a link's full
// promise lands even when only one half changed and the arm re-asserts
// a range the seek just cancelled. The CALLER owns the
// bookkeeping: it records `next` as the last-applied seed on EVERY
// resolution (nulls included — a no-promise rewrite becomes the new
// baseline), so a repeat of the last value resolves equal and applies
// nothing.
export function entrySeedPlan(prev, next) {
  const p = prev || { seek: null, loop: null };
  const n = next || { seek: null, loop: null };
  const seekNew = n.seek != null && n.seek !== p.seek;
  const loopNew =
    n.loop != null && (p.loop == null || p.loop.from !== n.loop.from || p.loop.to !== n.loop.to);
  const distinct = seekNew || loopNew;
  return { applySeek: distinct && n.seek != null, applyLoop: distinct && n.loop != null };
}

// profileBackTarget resolves the player profile's top-left back button: the
// players list it lives in, unless a drill-down named where to return (the
// route's ?back= origin, durable and deep-linkable). The page the user came
// from is not the target: the back button always goes to the list.
export function profileBackTarget(query) {
  const explicit = query && query.back;
  if (explicit) return '/' + explicit;
  return '/profiles';
}

// MATCH_FAMILY — THE set of route names that are the match view: its
// shell (#/match/:id[/<tab>]), the event browser (#/replay/:id).
// It is THE nav-level partition behind the sidebar's Match action (L4):
// Library claims `library` alone, Match claims exactly this set, so
// exactly one action lights up per route. The same set gates the Match
// action's target memory — active() and isNavEnabled() below share this
// one criterion (lead ruling: they must never diverge).
export const MATCH_FAMILY = new Set(['match', 'replay']);

// PROFILE_FAMILY — the same partition for the Profiles action: the
// player directory and a player's own page. The whole FAMILY is what
// the action remembers (lead ruling: the last PLACE in the tab, list or
// player), and — like MATCH_FAMILY — active() and the memory store and
// validate below share this ONE set, so they can never diverge (the
// wave's own ruling: no second `route name === 'player'` branch exists
// anywhere in the helpers).
export const PROFILE_FAMILY = new Set(['profiles', 'player']);

// MAPS_FAMILY — the Maps action's partition, the same shape as PROFILE_FAMILY: the
// map directory and one map's page. The Maps action remembers the last place in the family.
export const MAPS_FAMILY = new Set(['maps', 'map']);
// The Utility library family: the library's one route name (every kind tab is that route).
export const UTILITY_FAMILY = new Set(['utilitylibrary']);

// resolveNavTarget / isNavEnabled — THE shared decision pair for a nav
// action's click, consumed by App.svelte's rail so the disabled state and
// the click's target can never disagree (L4). `ctx` is
// { lastMatchHash, lastProfilesHash, lastMapsHash }: App's SESSION-SCOPED memory of
// the last hash in each memory-backed action's family — the FULL
// path+query, so the tab returns to the exact page/tab/filter the user
// left (no pref, no viewstate, no route query; a link-shaped value
// lives in the URL, and this is a "where was I" breadcrumb, not one).
// The policy lives ON the action, never in a helper branch on its
// label — declared data, so a future memory-backed action states its
// own shape:
//   - an action without `memory` is always enabled and targets its own
//     `hash` (nothing changes for Library/Builder/SQL/Settings);
//   - `memory: 'gate'` (Match) is enabled only while its memory names a
//     REAL match — id > 0, since `#/match` without an id already parses
//     to the library route (router.js) and `#/match/0` is no match —
//     and then targets that remembered hash VERBATIM (full hash:
//     Replay/Compare land where the user left off). With no usable
//     memory it falls back to its `hash` (the Library) — unreachable in
//     practice: the rail disables the button, so the fallback only keeps
//     a stray click honest;
//   - `memory: 'fallback'` (Profiles) is ALWAYS enabled — there is
//     always a directory to go to — and targets its remembered hash
//     when that memory is usable, else its own `hash` (the list).
//     Booting on (or visiting) any PROFILE_FAMILY route stores that
//     full hash; anything else leaves the memory alone.
export function isNavEnabled(action, ctx) {
  if (!action || !action.memory) return true;
  if (action.memory === 'fallback') return true;
  return rememberedFor(action, ctx) !== null;
}

export function resolveNavTarget(action, ctx) {
  if (!action) return '/library';
  if (!action.memory) return action.hash;
  return rememberedFor(action, ctx) || action.hash;
}

// rememberedFor — the memory named by the ACTION's own family as a
// USABLE target: a non-empty hash that still parses to a route of that
// family (plus the memory's own extra rule — Match's real-id gate; the
// profile family has none: the directory itself is a valid target, so
// a stored `#/profiles` is usable). The parse is the whole check (no
// second shape knowledge here): a stale or hand-edited memory that no
// longer parses simply falls back, and one that parses to a
// since-deleted record lands on the view's own "not found" (accepted: a
// stale memory is the user's own trail).
function rememberedFor(action, ctx) {
  const raw = ctx && ctx[action.memoryKey];
  if (!raw) return null;
  const r = parseHash(String(raw));
  if (!(action.family || new Set()).has(r.name)) return null;
  if (action.needsId && !(r.id > 0)) return null;
  return String(raw);
}

// NAV_ACTIONS is the one sidebar action list: App.svelte renders it as
// the sidebar buttons (active(route) drives the highlight). Membership and
// order live here; a nav entry added here appears in the rail.
//
// `icon` is a codicon class for the icon-only sidebar rail: the button
// shows only the glyph and carries `label` in its title/aria-label (hover
// tooltip). `bottom: true` partitions the list for the sidebar LAYOUT
// only — App.svelte pins those entries at the rail's foot (Settings as a
// gear). Reports is gone from the nav
// list (it is a match-view tab now).
// `memory` marks the memory-backed actions (Match, Profiles) — see
// resolveNavTarget/isNavEnabled above. Its VALUE is the POLICY and the
// rest is declared data, so the helpers never branch on an action's
// identity: `family` is the route-name set the action owns (also what
// active() claims — ONE set, so highlight and memory can never
// diverge), `memoryKey` is the ctx field App stores it under, `needsId`
// adds Match's real-id gate (the only extra usability rule), and the
// action's `hash` is its no-memory fallback, never its live target.
export const NAV_ACTIONS = [
  {
    label: 'Library',
    icon: 'codicon-library',
    hash: '/library',
    // The Library is the list itself — the hub every match detail view is
    // reached FROM, but no longer the tab those views light up: the Match
    // action below owns the match family (MATCH_FAMILY).
    active: (r) => r.name === 'library',
  },
  {
    label: 'Match',
    icon: 'codicon-vm', // this tab goes back to the last match view
    hash: '/library', // fallback only — the live target is the remembered hash (see above)
    memory: 'gate',
    family: MATCH_FAMILY,
    memoryKey: 'lastMatchHash',
    needsId: true,
    // Lights up over the whole match family, by NAME (the exactly-one-
    // action invariant is a name partition; the id>0 gate belongs to
    // isNavEnabled, which decides where the click GOES).
    active: (r) => MATCH_FAMILY.has(r.name),
  },
  {
    label: 'Profiles',
    icon: 'codicon-person',
    hash: '/profiles', // fallback only — the live target is the remembered hash (see above)
    memory: 'fallback', // always enabled: the directory itself is always a target
    family: PROFILE_FAMILY,
    memoryKey: 'lastProfilesHash',
    // The player directory AND a player's own page are this action's
    // family: a row click drills into the player profile
    // (#/player/:steamid), which is Profiles-active — and clicking the
    // tab again returns to the last place in it (the profile's back
    // button still returns to the list, profileBackTarget).
    active: (r) => PROFILE_FAMILY.has(r.name),
  },
  // The Maps pillar (a top-level view beside Match and Profiles): the map directory, and a map's
  // own page (#/map/:name). Memory-backed like Profiles ('fallback'): always enabled.
  {
    label: 'Maps',
    icon: 'codicon-map',
    hash: '/maps', // fallback only — the live target is the remembered hash (see above)
    memory: 'fallback',
    family: MAPS_FAMILY,
    memoryKey: 'lastMapsHash',
    active: (r) => MAPS_FAMILY.has(r.name),
  },
  // The Utility library (a top-level view after Maps): the owner's pinned grenade throws, one table
  // with map and kind filters (#/utility-library; an older /<kind> segment is accepted and ignored).
  // Memory-backed like Maps ('fallback'): the tab returns to the library it last showed this session.
  {
    label: 'Utility library',
    icon: 'codicon-cloud',
    hash: '/utility-library/flash', // fallback only — the live target is the remembered hash
    memory: 'fallback',
    family: UTILITY_FAMILY,
    memoryKey: 'lastUtilityHash',
    active: (r) => UTILITY_FAMILY.has(r.name),
  },
  { label: 'Metric builder', icon: 'codicon-symbol-operator', hash: '/builder', active: (r) => r.name === 'builder' },
  // The Reports builder authors report templates (its own top-level
  // route — see router.js: NOT a /reports sub-path). Single-route action,
  // so — like Builder and the SQL console — it carries NO `memory`
  // field: nothing to remember, always enabled, the click targets its
  // own hash (lib/nav.js resolveNavTarget/isNavEnabled).
  {
    label: 'Reports builder',
    icon: 'codicon-file-code',
    hash: '/reportbuilder',
    active: (r) => r.name === 'reportbuilder',
  },
  // The Component builder authors components (its own top-level route, a
  // sibling of the two builders above — see router.js). Single-route
  // action: no `memory` field, always enabled, like Reports builder.
  {
    label: 'Component builder',
    icon: 'codicon-layout',
    hash: '/componentbuilder',
    active: (r) => r.name === 'componentbuilder',
  },
  // Analysis primitives (power-user): the folder entry hosting the Zones
  // and Analysis rules sub-tabs (its own top-level route, parsed on its
  // own name — see router.js). Single-route action, always enabled (no
  // memory field). The icon is codicon-symbol-misc — a triangle, circle
  // and square — matching the entry's name (owner request).
  {
    label: 'Analysis primitives',
    icon: 'codicon-symbol-misc',
    hash: '/zones',
    active: (r) => r.name === 'zones',
  },
  { label: 'SQL console', icon: 'codicon-database', hash: '/sql', active: (r) => r.name === 'sql' },
  {
    label: 'Settings',
    icon: 'codicon-settings-gear',
    hash: '/settings',
    active: (r) => r.name === 'settings',
    bottom: true, // sidebar: pinned gear at the rail's foot (see above)
  },
];


// withSubHash is the hash of a match's sub-tab: the match's route with its tab and sub-tab id, keeping
// the query unless keepQuery is false (which drops the kinds and round asked of the old sub-tab; other
// params stay). Null when the hash is not this match's route.
export function withSubHash(hash, matchId, tab, id, keepQuery = true) {
  const [, route, routeId] = hash.replace(/^#/, '').split(/[/?]/);
  if (matchId == null || route !== 'match' || routeId !== String(matchId)) return null;
  const q = hash.indexOf('?');
  let query = q >= 0 ? hash.slice(q) : '';
  if (!keepQuery && query) {
    const params = new URLSearchParams(query.slice(1));
    params.delete('kinds');
    params.delete('round');
    const rest = params.toString();
    query = rest ? `?${rest}` : '';
  }
  return `#${['', 'match', matchId, matchTabSlug(tab), id.toLowerCase()].join('/')}${query}`;
}
