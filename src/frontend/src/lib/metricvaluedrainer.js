// The metric value read queue, for the match view, the profile view and the
// round, series and state reads. One drainer per process, alive for the life of
// the page: it blocks while nothing is queued and wakes on the next enqueue, so
// a read after any idle gap resolves with no re-spawn. A pass takes the queued
// reads whose scope no running pass holds, and sends backend calls grouped by
// kind; passes of different scopes run at once, so a held read never holds the
// reads queued behind it. Each caller resolves once all of its ids (or its
// unit) have arrived.
//
// A read has a kind, a subject and a scope, the key the newest-wins rule
// compares:
//   match   "match:<matchID>"              per subject, chunked by BATCH_CHUNK
//   round   "round:<matchID>:<round>"      per subject, chunked by BATCH_CHUNK
//   series  "series:<steamID>"             per subject, chunked by BATCH_CHUNK
//   player  "player:<steamID>"             batched: one call per pass, all steam ids
//   state   "state:<match|player>:<id>"    batched: one call per pass, all units
//   record  "record:<unit>:<read>:<args>"   one call per scope; the unit is match:<id>,
//                                          player:<steamID> or library; the read carries
//                                          its own fetch closure and names no metric ids
//   sql     "sql:<bound sql text>"         one call per scope; the read carries its own
//                                          fetch closure and names no metric ids
// Reads of the same scope in one pass share one backend call per chunk. A
// batched kind sends every request of that kind in the pass in one call; its
// metric ids are chunked by BATCH_CHUNK, its subjects are not.
//
// The newest request wins, across all kinds. The scope of the most recent
// read (latestScope) is served first, and a chunk of any other scope is held
// back while a read for latestScope is waiting: queued, or in the same pass,
// or (for a later chunk) in flight in another pass. A read of another scope
// that has not yet been sent is not held by a held call of an unrelated pass.
// A batched call is held back the same way when latestScope is not one of its
// scopes. A held-back caller is
// re-queued, never rejected, and completes in a later pass. A chunk already in
// flight is not aborted. A re-queued caller is parked until a pass that issued
// a call ends, or a read is enqueued: a parked caller is not picked again at
// once, so a held-back read cannot spin the loop.
//
// A scope's ids go out in chunks of BATCH_CHUNK. The first pass is a
// microtask (the wake), not a synchronous call, so reads enqueued in the same
// tick join it. No timers anywhere in this module.
//
// stop() is the teardown: it rejects every queued and in-flight caller with
// one clear error, drops the queue, and makes later reads fail fast. Every
// caller settles exactly once (a per-request flag guards resolve and reject),
// so a batch that returns after stop() is ignored.
//
// Owners. A read carries the owner lifetime of the component that made it
// (componentruntime/owner.js; LIVE_OWNER when none is given). A request keeps
// the set of live owners waiting on it: a caller that shares a request attaches
// its owner, and when an owner ends it detaches. A request whose last owner has
// ended is dropped: a queued one leaves the queue, an in-flight one rejects at
// once with OwnerGoneError. An in-flight chunk is not aborted (there is no
// cancel on the backend); its result is simply not delivered to a dropped
// request. A request with any live owner still runs, whoever else shares it.
//
// Failures. A failing per-subject chunk, or a failing batched call, rejects
// every caller in it. A state batch fails as a whole when the backend rejects
// any one unit, so every state caller of that pass rejects; the next pass is
// unaffected. readState refuses a malformed unit (a scope other than match or
// player, or an empty id) before it is queued, so only its own caller fails.
//
// Run: node --test src/lib/metricvaluedrainer.test.js (from frontend/)

import { LIVE_OWNER, OwnerGoneError } from './componentruntime/owner.js';

export const STOPPED_MESSAGE = 'the metric value reader was stopped';

// Ids per backend call. A scope with more ids is read in chunks of this size.
export const BATCH_CHUNK = 8;

const unitKey = (scope, id) => `${scope}\u0000${id}`;

/**
 * @typedef {(subject: any, metricIDs: number[]) => Promise<Array<{metricId: number, values: any[], error: string}>>} FetchSubject
 *   one backend call for one subject (a match id, a round, a steam id); returns
 *   one entry per requested metric id.
 * @typedef {(steamIDs: string[], metricIDs: number[]) => Promise<Array<{steamId: string, metricId: number, values: any[], error: string}>>} FetchPlayers
 *   one backend call for every steam id of a pass; one entry per (steam id, metric id).
 * @typedef {(units: {scope: string, id: string}[]) => Promise<Array<{scope: string, id: string, states: any[]}>>} FetchStates
 *   one backend call for every unit of a pass; one entry per unit.
 */

/**
 * @param {{match: FetchSubject, round: FetchSubject, series: FetchSubject,
 *   player: FetchPlayers, state: FetchStates}} fetchers one fetcher per kind.
 * @param {{signal?: AbortSignal}} [opts] aborting the signal is the same as stop().
 */
export function createMetricValueDrainer(fetchers, { signal } = {}) {
  let queue = [];
  const inflight = new Set(); // requests in a pass, not yet settled
  let started = false;
  let stopped = false;
  let wake = null; // resolves the blocked loop when a read is enqueued
  let latestScope = null; // scope of the most recent read request
  const reqOf = new WeakMap(); // returned promise -> its request

  function finish(req, ok, value) {
    if (req.done) return;
    req.done = true;
    inflight.delete(req);
    for (const off of req.owners.values()) if (off) off();
    req.owners.clear();
    if (ok) req.resolve(value);
    else req.reject(value);
  }

  // attach adds owner to the request's live owners (the waiter count is the
  // set's size). The owner's end detaches it.
  function attach(req, owner) {
    if (req.done || req.owners.has(owner)) return;
    req.owners.set(owner, null);
    const off = owner.onEnd(() => detach(req, owner));
    // A dead owner ends at once inside onEnd: then it is already detached.
    if (req.owners.has(owner)) req.owners.set(owner, off);
  }

  // detach removes an ended owner; the last one gone drops the request.
  function detach(req, owner) {
    if (req.done || !req.owners.has(owner)) return;
    const off = req.owners.get(owner);
    req.owners.delete(owner);
    if (off) off();
    if (req.owners.size === 0) drop(req);
  }

  // drop settles a request nobody live waits on: it leaves the queue (a
  // requeued one included) and rejects quietly. An in-flight chunk keeps
  // running; finish() makes its result a no-op for this request.
  function drop(req) {
    queue = queue.filter((r) => r !== req);
    req.dropped = true;
    finish(req, false, new OwnerGoneError());
  }

  function enqueue(req) {
    queue.push(req);
    latestScope = req.scope;
    if (!started) {
      // Start as a microtask so the reads of this tick queue before the first pass.
      started = true;
      queueMicrotask(loop);
    }
    kick();
  }

  // Unparks the queued reads and wakes the loop if it is blocked.
  function kick() {
    for (const r of queue) r.parked = false;
    if (wake) {
      const w = wake;
      wake = null;
      w();
    }
  }

  // Starts a pass of every queued read whose scope no running pass holds, and
  // does not wait for it: the loop goes on to the next pass at once. So a held
  // read of one scope holds only the reads of that scope.
  async function loop() {
    while (!stopped) {
      const busy = new Set([...inflight].map((r) => r.scope));
      const pass = queue.filter((r) => !r.parked && !busy.has(r.scope));
      if (pass.length === 0) {
        await new Promise((resolve) => {
          wake = resolve;
        });
        continue;
      }
      const taken = new Set(pass);
      queue = queue.filter((r) => !taken.has(r));
      const ctx = { issued: false }; // set when the pass sends a backend call
      for (const r of pass) {
        inflight.add(r);
        r.pass = ctx;
      }
      runPass(pass, ctx).then(() => {
        if (ctx.issued) kick();
      });
    }
  }

  // True while a read for scope is waiting in the queue, or is in flight in the
  // same pass (ctx). A read in flight in another pass holds only a call that
  // is already under way (mid): a read that has not yet been sent is not held
  // by an unrelated pass's held call.
  function hasPending(scope, ctx, mid) {
    for (const r of queue) if (r.scope === scope) return true;
    for (const r of inflight) if (r.scope === scope && (mid || r.pass === ctx)) return true;
    return false;
  }

  // A chunk (or batched call) over scopes is held back while a read of a scope
  // outside it is the newest request and has reads waiting.
  function preempted(scopes, ctx, mid = false) {
    return !scopes.has(latestScope) && hasPending(latestScope, ctx, mid);
  }

  async function runPass(pass, ctx) {
    const perScope = new Map(); // scope -> reqs of a per-subject kind
    const players = [];
    const states = [];
    const records = new Map(); // scope -> record and sql reads of that scope
    for (const req of pass) {
      if (req.kind === 'player') players.push(req);
      else if (req.kind === 'state') states.push(req);
      else if (req.kind === 'record' || req.kind === 'sql') {
        let reqs = records.get(req.scope);
        if (!reqs) records.set(req.scope, (reqs = []));
        reqs.push(req);
      } else {
        let reqs = perScope.get(req.scope);
        if (!reqs) perScope.set(req.scope, (reqs = []));
        reqs.push(req);
      }
    }
    const tasks = [...perScope].map(([scope, reqs]) => ({
      scopes: new Set([scope]),
      run: () => runGroup(scope, reqs, ctx),
    }));
    if (players.length) {
      tasks.push({ scopes: new Set(players.map((r) => r.scope)), run: () => runPlayers(players, ctx) });
    }
    if (states.length) {
      tasks.push({ scopes: new Set(states.map((r) => r.scope)), run: () => runStates(states, ctx) });
    }
    for (const [scope, reqs] of records) {
      tasks.push({ scopes: new Set([scope]), run: () => runRecord(scope, reqs, ctx) });
    }
    // The newest scope's tasks go first, so their first call is issued before
    // the other tasks are considered.
    tasks.sort((a, b) => b.scopes.has(latestScope) - a.scopes.has(latestScope));
    await Promise.all(tasks.map((t) => t.run()));
  }

  // One per-subject scope's reads of this pass, in chunks of BATCH_CHUNK ids. A
  // held-back chunk re-queues the callers still waiting; they keep the ids they got.
  async function runGroup(scope, reqs, ctx) {
    const { kind, subject } = reqs[0]; // every req in a scope shares one key
    const scopes = new Set([scope]);
    const need = [...new Set(reqs.flatMap((r) => r.metricIDs.filter((id) => !r.got.has(id))))];
    for (let i = 0; i < need.length && !stopped; i += BATCH_CHUNK) {
      if (reqs.every((r) => r.done)) return; // every caller dropped: issue no more chunks
      if (preempted(scopes, ctx, i > 0 || reqs.some((r) => r.got.size > 0))) {
        requeue(reqs);
        return;
      }
      const ids = need.slice(i, i + BATCH_CHUNK);
      let entries;
      ctx.issued = true;
      try {
        entries = await fetchers[kind](subject, ids);
      } catch (e) {
        for (const r of reqs) finish(r, false, e);
        return;
      }
      if (stopped) return; // stop() already settled these callers
      const byId = new Map((entries || []).map((en) => [en.metricId, en]));
      deliver(reqs, ids, (_r, id) => byId.get(id));
    }
  }

  // Every player read of the pass, in one backend call per chunk of metric ids.
  // The call names each steam id that still waits on one of the ids in the chunk.
  async function runPlayers(reqs, ctx) {
    const scopes = new Set(reqs.map((r) => r.scope));
    const need = [...new Set(reqs.flatMap((r) => r.metricIDs.filter((id) => !r.got.has(id))))];
    for (let i = 0; i < need.length && !stopped; i += BATCH_CHUNK) {
      const live = reqs.filter((r) => !r.done);
      if (live.length === 0) return;
      const ids = need.slice(i, i + BATCH_CHUNK);
      const wanting = live.filter((r) => r.metricIDs.some((id) => ids.includes(id) && !r.got.has(id)));
      if (wanting.length === 0) continue;
      if (preempted(scopes, ctx, i > 0 || reqs.some((r) => r.got.size > 0))) {
        requeue(reqs);
        return;
      }
      const steamIDs = [...new Set(wanting.map((r) => r.subject))];
      let entries;
      ctx.issued = true;
      try {
        entries = await fetchers.player(steamIDs, ids);
      } catch (e) {
        for (const r of reqs) finish(r, false, e);
        return;
      }
      if (stopped) return;
      const byKey = new Map((entries || []).map((en) => [unitKey(en.steamId, en.metricId), en]));
      deliver(wanting, ids, (r, id) => byKey.get(unitKey(r.subject, id)));
    }
  }

  // Every state read of the pass in ONE backend call. A state read names no
  // metric ids: its unit's whole result settles it.
  async function runStates(reqs, ctx) {
    const live = reqs.filter((r) => !r.done);
    if (live.length === 0) return;
    const scopes = new Set(live.map((r) => r.scope));
    if (preempted(scopes, ctx)) {
      requeue(live);
      return;
    }
    const units = [...new Map(live.map((r) => [unitKey(r.subject.scope, r.subject.id), r.subject])).values()];
    let entries;
    ctx.issued = true;
    try {
      entries = await fetchers.state(units);
    } catch (e) {
      for (const r of live) finish(r, false, e);
      return;
    }
    if (stopped) return;
    const byUnit = new Map((entries || []).map((en) => [unitKey(en.scope, en.id), en]));
    for (const r of live) {
      if (r.done) continue;
      const en = byUnit.get(unitKey(r.subject.scope, r.subject.id));
      if (!en) finish(r, false, new Error(`no state result for ${r.subject.scope} ${r.subject.id}`));
      else finish(r, true, en.states || []);
    }
  }

  // Every record or sql read of one scope in the pass, in ONE call: the scope names
  // the unit (and its args, or the bound sql text), so the callers share the first
  // caller's fetch. A held-back scope re-queues its callers, as the other kinds do.
  async function runRecord(scope, reqs, ctx) {
    const live = reqs.filter((r) => !r.done);
    if (live.length === 0) return;
    if (preempted(new Set([scope]), ctx)) {
      requeue(live);
      return;
    }
    let value;
    ctx.issued = true;
    try {
      value = await live[0].subject.fetch();
    } catch (e) {
      for (const r of live) finish(r, false, e);
      return;
    }
    if (stopped) return; // stop() already settled these callers
    for (const r of live) finish(r, true, value); // a dropped caller is a no-op
  }

  // Moves the callers still waiting back onto the queue for a later pass.
  function requeue(reqs) {
    for (const r of reqs) {
      if (r.done) continue;
      inflight.delete(r);
      r.parked = true;
      queue.push(r);
    }
  }

  // Stores one chunk's entries on each caller that asked for those ids, and
  // settles a caller once all of its ids are in. lookup(req, id) is the entry
  // for one id of one caller. One failing id rejects only the callers that
  // asked for it.
  function deliver(reqs, ids, lookup) {
    for (const r of reqs) {
      if (r.done) continue;
      for (const id of r.metricIDs) {
        if (r.got.has(id) || !ids.includes(id)) continue;
        const en = lookup(r, id);
        if (!en) {
          finish(r, false, new Error(`no value result for metric ${id}`));
          break;
        }
        if (en.error) {
          finish(r, false, new Error(en.error));
          break;
        }
        r.got.set(id, en);
      }
      if (!r.done && r.metricIDs.every((id) => r.got.has(id))) {
        finish(r, true, r.metricIDs.flatMap((id) => r.got.get(id).values || []));
      }
    }
  }

  function stop() {
    if (stopped) return;
    stopped = true;
    const err = new Error(STOPPED_MESSAGE);
    const pending = [...queue, ...inflight];
    queue = [];
    for (const r of pending) finish(r, false, err);
    if (wake) {
      const w = wake;
      wake = null;
      w(); // let the blocked loop observe stopped and return
    }
  }

  if (signal) {
    if (signal.aborted) stop();
    else signal.addEventListener('abort', stop, { once: true });
  }

  // One read of kind for subject, made by owner. scope is the key the
  // newest-wins rule compares; two reads share a scope only when they name the
  // same unit.
  function makeRead(kind, subject, metricIDs, owner, scope) {
    const ids = [...new Set(metricIDs)];
    let req;
    const p = new Promise((resolve, reject) => {
      req = {
        kind,
        subject,
        scope,
        metricIDs: ids,
        got: new Map(),
        resolve,
        reject,
        done: false,
        dropped: false,
        parked: false, // re-queued by a held-back chunk; see kick()
        pass: null, // the pass ctx that runs it, while in flight
        owners: new Map(), // live owner -> its unsubscribe (the waiter count)
      };
    });
    reqOf.set(p, req);
    if (stopped) finish(req, false, new Error(STOPPED_MESSAGE));
    else if (!owner.alive()) finish(req, false, new OwnerGoneError()); // a dead owner starts nothing
    else {
      attach(req, owner);
      enqueue(req);
    }
    return p;
  }

  // The record kind's scope is "record:<unit>:<read>:<args>". A unit names what the
  // whole-record read is about; args is JSON-keyed, so the same unit, read and args share.
  function readRecordIn(unit, read, args, fetch, owner = LIVE_OWNER) {
    return makeRead('record', { fetch }, [], owner, `record:${unit}:${read}:${JSON.stringify(args ?? {})}`);
  }

  return {
    read: (matchID, metricIDs, owner = LIVE_OWNER) => makeRead('match', matchID, metricIDs, owner, `match:${matchID}`),
    readPlayer: (steamID, metricIDs, owner = LIVE_OWNER) =>
      makeRead('player', steamID, metricIDs, owner, `player:${steamID}`),
    readRound: (matchID, round, metricIDs, owner = LIVE_OWNER) =>
      makeRead('round', { matchID, round }, metricIDs, owner, `round:${matchID}:${round}`),
    readSeries: (steamID, metricIDs, owner = LIVE_OWNER) =>
      makeRead('series', steamID, metricIDs, owner, `series:${steamID}`),
    // readState is one unit's compute states (every metric of it). A malformed
    // unit is refused before it is queued, so it never reaches a batch.
    readState: (scope, id, owner = LIVE_OWNER) => {
      const unit = String(id ?? '');
      if ((scope !== 'match' && scope !== 'player') || unit === '') {
        return Promise.reject(new Error(`no metric state for unit ${scope} ${id}`));
      }
      return makeRead('state', { scope, id: unit }, [], owner, `state:${scope}:${unit}`);
    },
    // readRecord is one whole-record read of a match: read is the method name,
    // args the non-id arguments (JSON-keyed into the scope), and fetch the one
    // backend call. Reads with the same match, read and args share one call.
    readRecord: (matchID, read, args, fetch, owner = LIVE_OWNER) =>
      readRecordIn(`match:${matchID}`, read, args, fetch, owner),
    // readRecordIn is readRecord for any record unit: "match:<id>", "player:<steamID>"
    // or "library". The unit is the scope's subject; it never collides with the
    // per-subject kinds, because every record scope starts with "record:".
    readRecordIn,
    // readSQL is one bound SQL text read (a component query). sql is the text
    // after bind substitution, so two reads of the same bound text share one call
    // and different binds never do. fetch is the one backend call.
    readSQL: (sql, fetch, owner = LIVE_OWNER) =>
      makeRead('sql', { fetch }, [], owner, `sql:${String(sql)}`),
    // share adds owner as a waiter on a request already returned by a read (a
    // shared cache hit). Nothing happens for any other promise.
    share: (promise, owner) => {
      const req = reqOf.get(promise);
      if (req) attach(req, owner);
    },
    // dropped says whether a returned promise was dropped for lack of live owners.
    dropped: (promise) => {
      const req = reqOf.get(promise);
      return Boolean(req && req.dropped);
    },
    stop,
    stopped: () => stopped,
  };
}
