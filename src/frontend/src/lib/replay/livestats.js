// livestats.js — the player card's LIVE K/D/A + ADR at the playhead.
// DATA-BOUNDARY-EXCEPTION-8 — Replay's playhead-bounded live values are computed from the replay's own stream at the playhead — never stored, no other surface shows them; declared in PRODUCT.md Replay exemption.
//
// The rules are the producer's (internal/library/replayanalysis.go
// buildScoreStats) and arrive in the replay analysis stream as contributions:
//   kda     [seq, tick, killer, victim, assister]  one per credited live kill:
//           killer +1 K, victim +1 D, assister +1 A ('' = no credit there)
//   dmg     [seq, tick, attacker, amount]          one per counted live damage
//           event: the capped damage the scoreboard's DMG sums
//   rounds  [startTick, started]                   cumulative counted rounds
//           started at each start tick: ADR's denominator at the playhead
// The producer decides what counts, which side, which round and the caps, so
// the scoreboard (store.GetScoreboard) and the playhead agree by construction.
// This module only sums the contributions with tick <= playhead and divides.
//
// Pure (no DOM, no services, no globals). Replay holds one cursor per match and
// folds forward per playhead tick (createLiveStatsCursor / liveStatsIncremental);
// a backward seek, a new stream identity or a non-finite playhead rebuilds from
// zero. Pending (no current analysis stream) passes stats = null: every row
// reports k/d/a/adr null, never 0.

// statsFromStream normalises the stream's contribution arrays once per stream:
// the rows are sorted by tick (stable, so seq order holds within a tick).
// Returns null for a pending or absent stream.
export function statsFromStream(doc) {
  if (!doc || typeof doc !== 'object' || !doc.stats) return null;
  const s = doc.stats;
  // A row without a finite tick cannot be placed at the playhead: dropped.
  const usable = (rows, at) => (Array.isArray(rows) ? rows.filter((r) => Number.isFinite(Number(r[at]))) : []);
  const byTick = (a, b) => a[1] - b[1];
  const kda = usable(s.kda, 1).sort(byTick);
  const dmg = usable(s.dmg, 1).sort(byTick);
  const rounds = usable(s.rounds, 0).sort((a, b) => a[0] - b[0]);
  return { kda, dmg, rounds };
}

function bump(m, id, n) {
  if (!id) return;
  m.set(id, (m.get(id) || 0) + n);
}

// newAcc — the four counters, keyed by steam id.
function newAcc() {
  return { kills: new Map(), deaths: new Map(), assists: new Map(), dmg: new Map() };
}

// createLiveStatsCursor — the fold state one Replay derived owns. The contract:
// liveStatsIncremental(cursor, stats, opts) is the same output as a fresh
// cursor folded to the same tick, for any playhead sequence.
export function createLiveStatsCursor() {
  return {
    stats: null, // the statsFromStream identity the counters reflect
    tick: Number.NEGATIVE_INFINITY, // the playhead the counters reflect
    next: 0, // index of the first kda row not yet folded
    nextDmg: 0, // index of the first dmg row not yet folded
    nextRound: 0, // index of the first rounds row not yet folded
    started: 0, // ADR denominator at `tick`
    acc: newAcc(),
  };
}

function resetCursor(c, stats) {
  c.stats = stats;
  c.tick = Number.NEGATIVE_INFINITY;
  c.next = 0;
  c.nextDmg = 0;
  c.nextRound = 0;
  c.started = 0;
  c.acc = newAcc();
}

// advanceCursor folds every row whose tick is in (c.tick, playhead].
function advanceCursor(c, playhead) {
  const { kda, dmg, rounds } = c.stats;
  while (c.next < kda.length && Number(kda[c.next][1]) <= playhead) {
    const [, , killer, victim, assister] = kda[c.next];
    bump(c.acc.kills, String(killer || ''), 1);
    bump(c.acc.deaths, String(victim || ''), 1);
    bump(c.acc.assists, String(assister || ''), 1);
    c.next++;
  }
  while (c.nextDmg < dmg.length && Number(dmg[c.nextDmg][1]) <= playhead) {
    const [, , attacker, amount] = dmg[c.nextDmg];
    bump(c.acc.dmg, String(attacker || ''), Number(amount) || 0);
    c.nextDmg++;
  }
  while (c.nextRound < rounds.length && Number(rounds[c.nextRound][0]) <= playhead) {
    c.started = Number(rounds[c.nextRound][1]) || 0;
    c.nextRound++;
  }
  c.tick = playhead;
}

// emit — the output rows: one per roster steam id (plus any id the counters
// touched). adr is null while no counted round has started.
function emit(acc, started, steamIds, pending) {
  const out = new Map();
  const rowFor = (id) => {
    let row = out.get(id);
    if (!row) {
      row = { k: 0, d: 0, a: 0, adr: null, pending };
      out.set(id, row);
    }
    return row;
  };
  for (const id of steamIds) {
    if (id) rowFor(id);
  }
  for (const m of [acc.kills, acc.deaths, acc.assists, acc.dmg]) {
    for (const id of m.keys()) rowFor(id);
  }
  for (const [id, n] of acc.kills) out.get(id).k = n;
  for (const [id, n] of acc.deaths) out.get(id).d = n;
  for (const [id, n] of acc.assists) out.get(id).a = n;
  if (pending) {
    for (const row of out.values()) {
      row.k = null;
      row.d = null;
      row.a = null;
    }
  }
  if (started > 0) {
    for (const id of out.keys()) out.get(id).adr = (acc.dmg.get(id) || 0) / started;
  }
  return out;
}

// liveStatsIncremental — the playhead fold through a cursor.
//   stats    statsFromStream(doc), or null when the analysis is pending
//   opts.tick      the playhead tick (uiTick)
//   opts.steamIds  every roster steam id (slot order) — each gets a row
// Returns Map<steamId, {k, d, a, adr, pending}>.
export function liveStatsIncremental(cursor, stats, opts = {}) {
  const t = Number(opts.tick);
  const playhead = Number.isFinite(t) ? t : Number.NEGATIVE_INFINITY;
  const steamIds = Array.isArray(opts.steamIds) ? opts.steamIds : [];
  // Anything but a statsFromStream result is pending (never folded).
  if (!stats || !Array.isArray(stats.kda) || !Array.isArray(stats.dmg) || !Array.isArray(stats.rounds)) {
    return emit(newAcc(), 0, steamIds, true);
  }
  if (!cursor) {
    const fresh = createLiveStatsCursor();
    resetCursor(fresh, stats);
    advanceCursor(fresh, playhead);
    return emit(fresh.acc, fresh.started, steamIds, false);
  }
  if (cursor.stats !== stats || playhead < cursor.tick) resetCursor(cursor, stats);
  if (playhead !== cursor.tick) advanceCursor(cursor, playhead);
  return emit(cursor.acc, cursor.started, steamIds, false);
}

// liveStats — the pure fold (no cursor): tests and one-shot reads.
export function liveStats(stats, opts = {}) {
  return liveStatsIncremental(null, stats, opts);
}
