// lib/replay/preload.js — the Replay view's PRE-EMPTIVE data bundle:
// tier 1 of the loading ladder (PRODUCT.md "### Defaults" — THE
// statement): warm the replay's data the moment the Match screen opens,
// so "Watch replay" usually resolves from memory instead of walking the
// ≥14-stage serial await chain in Replay's load().
//
// WHAT LIVES HERE — the UNcached heavy reads only. Reads already behind
// services.cachedRead (voice presence/
// index, sound presence/sounds) are merely PRIMED by the preload — they
// keep their single canonical home and their flush semantics, and
// Replay awaits them as usual (a cache hit). The bundle carries the
// rest: the replay meta, the player-state stream, the radar pack +
// decoded images, the positions FETCH AND parsePositions (the CPU that
// used to sit on the click path), loadWorld (fetch + grenade hydration
// + normalize), and the conn/blind/chat rows. The load-time PREFS are
// deliberately ABSENT (see the note at the bottom): kvstore writes emit
// no flush event, so a pref changed after this preload would be served
// stale — Replay reads them fresh at load time.
//
// WHAT IT IS NOT — deliberately neither viewstate nor URL (AGENTS.md
// "State placement": loading is transient — it never restores, never
// seeds, never becomes a query param) and NOT a second read-cache: this
// memo is keyed by match id alone and holds ONE shaped object, not
// arbitrary reads. services.invalidate() does not reach it, so it
// registers its own flush listeners (mirroring cachedRead's list
// exactly — see below).
//
// MEMORY — parsed positions are ≈28–30 MB per match, so a resolved
// bundle is expensive: at most MAX_BUNDLES resolved bundles are kept
// and the LEAST recently used one is evicted on a new preload (and on
// each settle — Map order is insertion order, and every hit re-inserts
// the entry at the tail to make it most-recent). In-flight entries are
// never evicted; a rejected one holds no bundle and is not counted.
// A dropped entry keeps running to completion — its result is simply
// no longer reachable, the same semantics as a read dropped from
// readCache mid-flight.
//
// Failures are captured into the memo (the stored promise carries a
// no-op handler, so a preload nobody awaits can never surface as an
// unhandled rejection). Within ONE visit Replay awaiting the same
// promise gets the rejection, renders its own loadError — and there is
// no refetch loop, because load() runs once per mount. The moment that
// failure is SURFACED, Replay calls dropRejectedReplayPreload() so a
// LATER visit retries fresh: a transient failure must not be sticky for
// the whole session (there is no retry button). Until it is surfaced,
// the memo keeps the rejection — that window is what makes "surface it
// exactly once" possible at all.
import {
  onEvent,
  subscribeJobProgress,
  getReplayMeta,
  getVoicePresence,
  getVoiceIndex,
  onAssetsChanged,
} from '../services.js';
import { loadState } from './state.js';
import { loadEventStream, loadRowsStream, loadSoundStream, chatRowsOf, blindDurationsOf } from './eventstream.js';
import { loadAnalysisStream, floorDocument, forgetAnalysisStream } from './analysisstream.js';

// The control kinds the card-visibility rule reads (playercard.js indexConnections).
const CONNECTION_KINDS = new Set(['player_connect', 'player_disconnect', 'bot_takeover']);
import { loadWorld } from './world.js';
import { parsePositions } from './engine.js';
import { voiceWindowTicks } from './voicewindows.js';
import { loadMapPack } from '../components/mapxform.js';
import { loadTileSet, releaseTiles } from '../components/radartiles.js';
import { loadSurfaceTiles, tileSection } from '../components/radarsurface.js';
import { fitTileParams } from './renderer.js';
import { parseDoorGeom } from './doors.js';
import { buildElevation } from './elevation.js';
import { normTickRate } from '../fmt.js';

// --- The stage ledger --------------------------------------------------------
// Canonical order = the serial chain Replay's load() would otherwise walk.
// Execution is CONCURRENT (state ‖ pack ‖ positions ‖ events ‖ primes;
// loadWorld waits on stateIndex + data.ticks), but the indicator
// names the EARLIEST stage still running: honest by construction — a stage
// is only ever shown while its own promise is unsettled — and stable as the
// groups finish out of order. Labels are display copy (these are not job
// stages, so StatusChip has no vocabulary for them); the view renders them
// beside the ONE progress widget. The prefs are NOT a stage here: Replay
// reads them fresh at load time (they never ride this ledger).
const STAGES = [
  'meta', // getReplayMeta — gates everything (no sidecar → nothing else)
  'match', // the cachedRead primes (voice/sounds)
  'state', // loadState: meta.json + stream fetch + decode + index
  'pack', // radar meta.json + the first view's tiles, or the radar images (determinate: i/N)
  'positions', // positions bytes (determinate: vs Content-Length)
  'parse', // parsePositions — CPU, no honest denominator → indeterminate
  'voice', // getVoiceIndex prime (only a match WITH voice reaches it)
  'world', // loadWorld: anchor read + grenade hydration (determinate while the bulk reads run: i/N grenade reads) + normalize
  'events', // conn + blind (+durations) + chat rows
];
const STAGE_LABEL = {
  meta: 'reading replay metadata',
  match: 'reading match rows',
  state: 'reading player state',
  pack: 'loading radar',
  positions: 'reading positions',
  parse: 'parsing positions',
  voice: 'reading voice data',
  world: 'loading world events',
  events: 'reading chat and events',
};

// --- The memo ----------------------------------------------------------------
const memos = new Map(); // String(matchId) -> entry
// Parsed positions ≈28–30 MB/match: keep the current match's bundle plus
// one recently-used (the ceiling of "at most one, max two"), LRU-first.
const MAX_BUNDLES = 2;

function newEntry() {
  const stages = new Map(
    STAGES.map((name) => [name, { name, done: 0, total: 0, unit: '', complete: false }]),
  );
  return {
    promise: null,
    bundle: null, // the resolved bundle (eviction counts these)
    rejected: false,
    stages,
    progress: { stage: STAGE_LABEL.meta, done: 0, total: 0, unit: '', pct: 0 },
    sig: `${STAGE_LABEL.meta}|0||0|0|0`,
    subs: new Set(),
  };
}

function headStage(entry) {
  for (const name of STAGES) {
    const st = entry.stages.get(name);
    if (st && !st.complete) return st;
  }
  return null;
}

// publish recomputes the head of the ledger and notifies subscribers — but
// only when something a viewer can SEE changed: the stage, the denominator
// or the PERMILLE bucket. The positions stream arrives in hundreds of
// chunks and subscribers are Svelte state writes, not a firehose.
//
// Two figures ride the snapshot. done/total/unit are the head stage's own
// (the detail line names its bytes or images). pct is the OVERALL fraction
// the bar shows: each stage is one share of the ledger; completed stages
// count whole and the head counts its own fraction when it has a
// denominator. An indeterminate head holds the overall value at the
// completed share, so the bar stays determinate from the first completed
// stage until the ledger settles: it never drops to 0 through parse, voice
// or events. Before any stage completes pct is 0 (the spinner). Stages never
// reopen, so pct only grows. While any stage is pending pct stays below 1;
// it reads 1 only once every stage has settled.
function publish(entry) {
  const st = headStage(entry);
  const p = {
    stage: st ? STAGE_LABEL[st.name] : '',
    done: st ? st.done : 0,
    total: st ? st.total : 0,
    unit: st ? st.unit : '',
    pct: 0,
  };
  const headFrac = p.total > 0 ? Math.min(1, p.done / p.total) : 0;
  let completed = 0;
  for (const name of STAGES) if (entry.stages.get(name).complete) completed++;
  if (!st) {
    p.pct = 1; // every stage settled: the figure stays at its end, it does not reset
  } else if (completed > 0) {
    // Capped below 1: the last stage's own 100% is not "loaded" until it settles.
    p.pct = Math.min(0.999, (completed + headFrac) / STAGES.length);
  }
  const bucket = Math.floor(headFrac * 1000);
  const sig = `${p.stage}|${p.total}|${p.unit}|${bucket}|${Math.floor(p.pct * 1000)}`;
  if (sig === entry.sig) return;
  entry.sig = sig;
  entry.progress = p;
  for (const cb of Array.from(entry.subs)) {
    try {
      cb(p);
    } catch {
      // a broken subscriber never breaks the load
    }
  }
}

function completeStage(entry, name) {
  const st = entry.stages.get(name);
  if (!st || st.complete) return;
  st.complete = true;
  publish(entry);
}

function updateStage(entry, name, patch) {
  const st = entry.stages.get(name);
  if (!st || st.complete) return;
  Object.assign(st, patch);
  publish(entry);
}

// evictBundles runs the LRU: Map order is insertion order (every hit
// re-inserts at the tail), so the first RESOLVED entry walked is the least
// recently used. In-flight and rejected entries hold no bundle and are
// never eviction candidates.
function evictBundles() {
  let resolved = 0;
  for (const e of memos.values()) if (e.bundle) resolved++;
  while (resolved > MAX_BUNDLES) {
    let oldest = null;
    for (const [k, e] of memos) {
      if (e.bundle) {
        oldest = k;
        break;
      }
    }
    if (!oldest) break;
    memos.delete(oldest);
    resolved--;
  }
}

// --- Invalidation ------------------------------------------------------------
// The SAME four events services.cachedRead flushes on (services.js — the
// data-change list). This memo mirrors that list EXACTLY because
// services.invalidate() clears readCache ONLY and never reaches here: a
// reprocess landing while a bundle is memoized would otherwise serve
// pre-reprocess rows forever. spectra:asset-progress stays out for the same
// reason it is out there (pure progress, no row changes). An in-flight
// preload keeps running — its bundle is simply no longer reachable.
for (const evt of [
  'spectra:library-changed',
  'spectra:job-done',
  'spectra:job-progress',
  'spectra:files-dropped',
]) {
  onEvent(evt, () => memos.clear());
}
// CS2 extraction (onAssetsChanged) is the same kind of change: a bundle
// read before the first extraction keeps its missing radar/world data
// until the memo drops, so the extraction's end drops it too.
onAssetsChanged(() => memos.clear());
// spectra:analysis-done is a DATA change the list above does not carry: a
// recompute replaces the match's analysis stream, but a bundle memoized while
// the analysis was pending keeps its world (overlay.smokes null → every smoke
// drawn as the fixed circle) and the analysis memo keeps its pending read. The
// utility library replay reads this bundle, and nothing else re-reads it, so
// the event drops both memos. Replay's own live refresh already re-reads.
onEvent('spectra:analysis-done', () => {
  memos.clear();
  forgetAnalysisStream();
});

// --- The library-job bail-out ------------------------------------------------
// Every spectra:* data event clears services' readCache, and
// spectra:job-progress fires every ~100 ms while a job runs — warming
// cached reads mid-import is systematically wasted. subscribeJobProgress
// (services.js) hands the CURRENT job snapshot to cb SYNCHRONOUSLY, so the
// first call primes the flag without waiting for an event and later
// job-progress/job-done events keep it current. The snapshot knows the
// jobs that have REPORTED progress (a just-enqueued job starts reporting
// within ~100 ms; whatever slips through that first window is dropped by
// the flush listeners above). Only the BACKGROUND start consults it —
// the correctness net does not depend on this check.
let jobsActive = false;
let jobsWatched = false;
function libraryJobsActive() {
  if (!jobsWatched) {
    jobsWatched = true;
    subscribeJobProgress((snap) => {
      jobsActive = !!(snap && snap.size);
    });
  }
  return jobsActive;
}

// preloadReplay starts (or joins) the bundle for one match.
//
//   preloadReplay(id)             — the BACKGROUND start (Match's tier-1
//                                   effect): returns the memoized promise,
//                                   or null while a library job is running
//                                   (nothing to await — callers of this
//                                   form are fire-and-forget).
//   preloadReplay(id, {force})    — the FOREGROUND start (Replay's load):
//                                   the user asked for the replay NOW, so
//                                   the job bail-out never applies; it
//                                   still never RESTARTS an in-flight or
//                                   resolved bundle ("start-if-missing,
//                                   await the same promise").
// entryFor is the start-if-missing core both forms share: it returns the memo
// entry (new, or the one already in flight/resolved), or null when a
// background start is bailed out by a running library job.
function entryFor(id, opts) {
  const key = String(id);
  const hit = memos.get(key);
  if (hit) {
    // LRU touch: re-insert at the tail so eviction drops another match.
    memos.delete(key);
    memos.set(key, hit);
    return hit;
  }
  if (!(opts && opts.force) && libraryJobsActive()) return null;
  const entry = newEntry();
  memos.set(key, entry);
  evictBundles();
  entry.slots = startStages(id, entry);
  // The no-op handler marks the stored promise handled (never an unhandled
  // rejection, even if the user never opens the replay); the .then chain is
  // what preloadReplay callers await, rejection included.
  entry.promise = assembleBundle(entry.slots).then(
    (bundle) => {
      entry.bundle = bundle;
      evictBundles();
      return bundle;
    },
    (e) => {
      entry.rejected = true;
      throw e;
    },
  );
  entry.promise.catch(() => {});
  return entry;
}

// preloadReplay starts (or joins) the bundle for one match.
//
//   preloadReplay(id)             — the BACKGROUND start (Match's tier-1
//                                   effect): returns the memoized promise,
//                                   or null while a library job is running
//                                   (nothing to await — callers of this
//                                   form are fire-and-forget).
//   preloadReplay(id, {force})    — the FOREGROUND start: the user asked for
//                                   the replay NOW, so the job bail-out never
//                                   applies; it still never RESTARTS an
//                                   in-flight or resolved bundle.
export function preloadReplay(id, opts) {
  const entry = entryFor(id, opts);
  return entry ? entry.promise : null;
}

// replayStages(id, {force}) is the PER-STAGE form Replay's progressive slots
// read: the same memo entry as preloadReplay (start-if-missing, one set of
// reads per match), returned as its stage promises — { meta, state, pack,
// positions, world, events }. Each one settles on its own: a stage's
// dependents wait on it in the view, not on the whole bundle. Null only for
// the background bail-out (never with {force}).
// `elevation` is the ONE exception: a promise created FRESH by every call
// (see startElevation) — it rides alongside the memo, never inside it.
export function replayStages(id, opts) {
  const entry = entryFor(id, opts);
  if (!entry) return null;
  const { meta, state, pack, positions, world, events } = entry.slots;
  return { meta, state, pack, positions, world, events, elevation: startElevation(entry, id) };
}

// replayElevation is the live refresh's read of the learned elevation index for
// an open replay (Replay's library-changed check): the same fresh read every
// open makes (startElevation), against the memo's pack. null when the match has
// no memo entry (it was never preloaded or was flushed).
export function replayElevation(matchId) {
  const entry = memos.get(String(matchId));
  return entry ? startElevation(entry, matchId, false) : Promise.resolve(null);
}

// startElevation — the learned elevation document (the analysis stream's
// `floors` block — the same bytes GET /api/elevation/<map> serves;
// replay/elevation.js) read FRESH ON EVERY OPEN: one promise per
// replayStages call, deliberately never stored on the memo entry.
//
// Why it must not be memoized (zones invalidation audit, 2026-12-11 — the
// replay bundle's under-invalidation finding): the background floor scan
// commits `floor_spots` and ANNOUNCES NOTHING — the whole floorlearn
// package has no emitter, and the two reachable producers (the boot scan
// and the post-extraction kick) fire none of this memo's flush events
// either. A document held by the memo therefore serves a pre-scan floor
// index across replay opens until one of the flush events or a restart,
// and chasing the class writer-by-writer would need a flush list for every
// unannounced writer. Reading the document here instead makes every open
// see the current learned data BY CONSTRUCTION — the same per-read
// rationale the zone editor's floor picker adopted (its floorsFor reads on
// every draw rather than dropping a cache). The pack half stays memoized:
// its writer (the extractor) announces onAssetsChanged, which the flush
// list above already covers.
//
// Cost: one local round trip per replay open (the first open paid this read
// inside the pack stage before; a repeat open now gains exactly one read).
// The raw read starts as soon as the map name is known — concurrent with
// the pack load, the point the pack stage used to start it at — and the
// index is built from the MEMOIZED pack's layers, so no pack work repeats.
// Fail-soft exactly like the door geometry: a 404, a rejected read or a
// malformed body answers null (no marks) and never rejects, so a floor
// document problem can never fail the load.
function startElevation(entry, id, reread = true) {
  const { gate, matchMapP, pack } = entry.slots;
  const rawP = gate.then((m) => {
    if (!m) return null;
    return matchMapP.then((mm) => {
      const map = (mm && mm.map) || '';
      if (!map) return null;
      // The floors ride the match's analysis stream (SIDECAR-PLAN S5): read fresh
      // here, since the floor scan's republish is not announced to the memo.
      // The live refresh (replayElevation) passes reread false: its analysis read
      // is already the memo's, so the floors come from that one stream.
      if (reread) forgetAnalysisStream();
      return loadAnalysisStream(id).then(floorDocument);
    });
  });
  return Promise.all([rawP, pack]).then(
    ([raw, p]) =>
      // The pack stage resolves to its empty shape when the pack or the map
      // is missing — no index, exactly as before (the fetch already fired
      // there and its answer was discarded; keep that behavior).
      raw && p && p.pack ? buildElevation(raw, p.transform ? p.transform.layers : null) : null,
    () => null,
  );
}

// onReplayPreloadProgress subscribes cb to the match's stage ledger
// ({stage, done, total, unit} — total 0 = indeterminate, never a
// fabricated percentage) and fires it immediately with the current
// snapshot; returns an unsubscribe ($effect cleanup). No memo for the id
// (never preloaded, already flushed) → a no-op unsubscribe: the caller's
// indicator simply has nothing to report.
export function onReplayPreloadProgress(matchId, cb) {
  const entry = memos.get(String(matchId));
  if (!entry) return () => {};
  entry.subs.add(cb);
  cb(entry.progress);
  return () => entry.subs.delete(cb);
}

// resetReplayPreload drops every memo — the test hook (the
// resetViewState()/resetIconManifest() precedent): jsdom drivers call it
// before each mount so every mount is a FRESH load against its own
// fixtures.
export function resetReplayPreload() {
  memos.clear();
}

// dropRejectedReplayPreload is Replay's "the failure was SURFACED" call:
// the view sets loadError from a bundle rejection, then drops THAT memo
// entry so a later visit retries fresh (within the visit nothing
// re-triggers load(), so the error still surfaces exactly once and there
// is no refetch loop). Guarded on entry.rejected: only a memo currently
// HOLDING a rejection can go — a healthy or in-flight entry is never
// dropped here (an unrelated startEngine failure surfacing through the
// same catch must not evict a good bundle), and dropping some other
// rejected entry would cost at most one extra refetch on the next visit,
// never stale data.
export function dropRejectedReplayPreload(id) {
  const key = String(id);
  const entry = memos.get(key);
  if (entry && entry.rejected) memos.delete(key);
}

// --- The bundle --------------------------------------------------------------

// startStages starts every stage of ONE memo entry at once and returns the
// stage promises. Replay's progressive slots read these (the uncached heavy
// reads, one promise each); the whole-bundle form (assembleBundle) awaits all
// of them. Every stage except the meta and the cachedRead primes waits on
// `gate`: a match with no sidecar resolves its gated stages to null, so no
// positions, state, pack or world read ever fires for it.
//   meta       getReplayMeta — the gate itself; a rejection is a hard failure
//   state      loadState — null when absent/corrupt (fail-soft)
//   pack       radar pack after the match row names the map — {pack, transform, img, layerImgs, layerTiles, doors} or null (doors = the map's door geometry, GET /api/doorgeom/<map>, fail-soft null). The learned ELEVATION document deliberately does NOT ride this stage — see startElevation, read fresh on every open
//   positions  positions fetch + parsePositions — the parsed store, or null
//   world      loadWorld — after state AND positions; null when gated
//   events     conn/blind/chat rows — {connRows, blinds, chatLines} or null
// The primes (cachedRead warm-ups: voice presence and sound presence) and the
// voice index prime are internal: they only warm keys the view's own
// cachedRead reads hit. (The map name is a meta.json fact, read from the meta
// gate — not primed here.)
// call(fn) runs a service read so that a synchronous throw becomes a
// rejection (the old async buildBundle did this implicitly).
const call = (fn) => new Promise((res) => res(fn()));

function startStages(id, entry) {
  // hard(): a rejection here is a SURFACED failure. The flag is set the moment
  // the stage rejects, so the view's surfacing call (dropRejectedReplayPreload)
  // always finds it.
  const hard = (p) =>
    p.catch((e) => {
      entry.rejected = true;
      throw e;
    });
  const skip = (...names) => {
    for (const n of names) completeStage(entry, n);
    return null;
  };

  const meta = hard(call(() => getReplayMeta(id)).finally(() => completeStage(entry, 'meta')));
  const gate = meta.then((m) => (m && m.hasSidecar ? m : null));

  // The map name is a meta.json fact (the sidecar's own header), so it is read
  // from the meta gate, not from a database read.
  const matchMapP = meta.then((m) => ({ map: (m && m.map) || '' })).catch(() => null);
  const voicePresenceP = call(() => getVoicePresence(id)).catch(() => null);
  const primesP = gate
    .then(async (m) => {
      if (!m) return;
      // The sound document is primed here (the one fetch per open): the sound gate
      // in Replay reads the same memoized rows.
      await Promise.all([voicePresenceP, loadSoundStream(id)]);
    })
    .finally(() => completeStage(entry, 'match'));

  const stateP = gate
    .then((m) => (m ? call(() => loadState(id)).catch(() => null) : skip('state')))
    .finally(() => completeStage(entry, 'state'));

  const packP = hard(
    gate.then((m) =>
      m ? matchMapP.then((mm) => loadPackStage((mm && mm.map) || '', entry)) : skip('pack'),
    ),
  );

  const positionsP = hard(gate.then((m) => (m ? fetchAndParse(id, m, entry) : skip('positions', 'parse'))));

  const eventsP = hard(gate.then((m) => (m ? readEvents(id, entry) : skip('events'))));

  // The voice index prime needs BOTH the presence flag and the parsed timeline
  // (its bucket count is span / tickRate: the args Replay re-derives, so the
  // primed cachedRead key is byte-identical). Fail-soft: the view's own read
  // carries the same .catch.
  const voiceP = gate
    .then(async (m) => {
      if (!m) return;
      try {
        const presence = await voicePresenceP;
        const data = await positionsP;
        if (presence && presence.hasVoice) {
          const tr = normTickRate(m.tickRate);
          const span = data.ticks[data.frames - 1] - data.ticks[0];
          await getVoiceIndex(id, Math.max(1, Math.ceil(span / tr)), voiceWindowTicks(tr)).catch(() => {});
        }
      } catch {
        /* fail-soft — the view's own read carries the same .catch */
      }
    })
    .finally(() => completeStage(entry, 'voice'));

  // THE one dependency chain: the helmet stamp's binary search and the kit
  // evidence need the state stream AND data.ticks, so loadWorld starts only
  // when both landed.
  const worldP = hard(
    gate.then(async (m) => {
      if (!m) return skip('world');
      const [stateIndex, data] = await Promise.all([stateP, positionsP]);
      const world = await loadWorld({
        matchId: id,
        players: m.players || [],
        stateIndex,
        ticks: data.ticks,
        tickRate: m.tickRate ?? 0,
        // The ONE determinate sub-denominator in this stage: the bulk grenade
        // reads report {done, total, unit} while they run.
        onProgress: (p) => updateStage(entry, 'world', p),
      });
      completeStage(entry, 'world');
      return world;
    }),
  );

  return {
    meta,
    state: stateP,
    pack: packP,
    positions: positionsP,
    world: worldP,
    events: eventsP,
    // internal (not a replayStages slot): startElevation reuses these
    // memoized reads so the fresh document fetch never repeats them.
    gate,
    matchMapP,
    primesP,
    voiceP,
  };
}

// assembleBundle — the whole-bundle form: awaits every stage, then shapes the
// object preloadReplay's callers receive (Match's background preload, and any
// caller that still wants the whole bundle).
async function assembleBundle(s) {
  const [meta, , stateIndex, packParts, data, world, ev] = await Promise.all([
    s.meta,
    s.primesP,
    s.state,
    s.pack,
    s.positions,
    s.world,
    s.events,
    s.voiceP,
  ]);
  return {
    meta,
    stateIndex,
    pack: packParts ? packParts.pack : null,
    packTf: packParts ? packParts.transform : null,
    radarImg: packParts ? packParts.img : null,
    layerImgs: packParts ? packParts.layerImgs : null,
    layerTiles: packParts ? packParts.layerTiles : null,
    doorGeom: packParts ? packParts.doors : null,
    data,
    world,
    connRows: ev ? ev.connRows : [],
    blinds: ev ? ev.blinds : { rows: [], durs: [] },
    chatLines: ev ? ev.chatLines : [],
  };
}

// fetchAndParse — the positions FETCH (determinate byte stage) + the
// parsePositions CPU (its own indeterminate stage: a two-pass walk over
// 84k–183k frames has no honest denominator, and we never invent one).
async function fetchAndParse(id, meta, entry) {
  const buf = await fetchPositions(id, entry);
  completeStage(entry, 'positions');
  const data = parsePositions(buf, ((meta && meta.players) || []).length || 10);
  completeStage(entry, 'parse');
  return data;
}

// fetchPositions — the ONE determinate byte denominator in the ladder:
// main.go's sidecar route sets Content-Length (handleSidecar, positions
// case), so done/total is honest. Without a length (or behind a bare
// fetch stub) the stage stays indeterminate — a percentage is never
// fabricated. The body is read as a STREAM when the runtime exposes one
// so the bar moves during the transfer; otherwise it falls back to
// arrayBuffer() with a single report at the end (old behavior).
async function fetchPositions(id, entry) {
  const res = await fetch(`/api/sidecar/${id}/positions`);
  if (!res.ok) throw new Error(`position data unavailable (HTTP ${res.status})`);
  const total =
    res.headers && typeof res.headers.get === 'function'
      ? Number(res.headers.get('content-length')) || 0
      : 0;
  if (total > 0) updateStage(entry, 'positions', { total, unit: 'bytes' });
  const report = (done) => {
    if (total > 0) updateStage(entry, 'positions', { done: Math.min(done, total) });
  };
  if (res.body && typeof res.body.getReader === 'function') {
    const reader = res.body.getReader();
    const chunks = [];
    let got = 0;
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      if (!value) continue;
      chunks.push(value);
      got += value.byteLength;
      report(got);
    }
    const out = new Uint8Array(got);
    let off = 0;
    for (const c of chunks) {
      out.set(c, off);
      off += c.byteLength;
    }
    report(got);
    return out.buffer;
  }
  const buf = await res.arrayBuffer();
  report(buf.byteLength);
  return buf;
}

// loadPackStage — Replay's pack loader MOVED here (the ONE canonical
// implementation; the view reads the result off the bundle): the
// extracted pack (local CS2) wins over the bundled metadata-only fallback
// at /maps/ (no art ships — see frontend/public/maps/README.md; a missing
// pack = a plain grid). The makeTransform() output rides along — the
// renderer consumes it instead of re-deriving the pack's fields. The
// image set is client-known once meta.json lists the files, so the decode
// phase reports honestly as i/N; the meta.json fetch itself has no
// denominator (indeterminate). A file that fails to decode resolves to
// null — the renderer skips that panel's pixels (the grid shows
// through), never an error.
async function loadPackStage(map, entry) {
  const empty = { pack: null, transform: null, img: null, layerImgs: null, layerTiles: null, doors: null };
  if (!map) {
    completeStage(entry, 'pack');
    return empty;
  }
  // Door geometry (GET /api/doorgeom/<map> — mappack/doorgeom.go): the
  // MAP-static door list rides the pack stage because both are keyed by
  // the map name. Fail-soft like every side channel: a map without a
  // <map>.doors artifact (no door entities on it — the common case), a
  // rejected read and a malformed document all answer null (no doors
  // drawn), and it NEVER rejects the stage — the radar still loads.
  const doorGeomP = (async () => {
    try {
      const res = await fetch(`/api/doorgeom/${encodeURIComponent(map)}`);
      if (!res.ok) return null; // 404 = the map has no door artifact
      return parseDoorGeom(await res.json());
    } catch {
      return null;
    }
  })();
  // Elevation is NOT read here any more: the learned floor document is read
  // FRESH ON EVERY OPEN by startElevation (see its note — the floor scan
  // announces nothing, so a document held by this memoized stage would serve
  // pre-scan floors across replay opens). The pack half stays here because
  // its writer (the extractor) announces onAssetsChanged.
  const p = await loadMapPack(map);
  if (!p || !p.meta) {
    completeStage(entry, 'pack');
    return { ...empty, doors: await doorGeomP };
  }
  // The layers, in the transform's order (one default layer for a single-layer pack).
  const layerDefs = Array.isArray(p.transform.layers) && p.transform.layers.length ? p.transform.layers : [null];
  const sections = layerDefs.map(tileSection);
  // A layer with a tile set draws from its tiles and never decodes its image. A map
  // with no tiles answers null for every section, and the images load as before.
  const sets = await Promise.all(sections.map((sec) => loadTileSet(p.base, sec)));
  const tiled = [];
  const imaged = [];
  sets.forEach((set, i) => (set ? tiled : imaged).push(i));
  const fileOf = (i) => {
    if (Array.isArray(p.meta.layers) && p.meta.layers.length) return (p.meta.layers[i] && p.meta.layers[i].file) || null;
    return i === 0 && p.meta.radar && p.meta.radar.file ? p.meta.radar.file : null;
  };
  // A map with tiles waits for the first view's tiles instead of the radar images (which
  // it does not load at all); the renderer then draws the layers from the same sets.
  // The tile wait covers the first view: every layer at the fit camera on this window
  // (the renderer's fit on the stage is near it; a finer level costs only the tiles the
  // view will not show, and the coarsest levels are always loaded). Tiles that fail count as done.
  // The wait holds its own pins (the holder); they are released once it settles, so the
  // renderer's draws decide what stays cached.
  const waitHolder = {};
  const fit = tiled.length
    ? fitTileParams(p.transform, globalThis.innerWidth || 1, globalThis.innerHeight || 1, globalThis.devicePixelRatio || 1, waitHolder)
    : null;
  const total = tiled.length + imaged.filter((i) => fileOf(i)).length;
  if (total) updateStage(entry, 'pack', { total, unit: tiled.length ? 'layers' : 'images' });
  let done = 0;
  const settled = () => {
    done++;
    updateStage(entry, 'pack', { done });
  };
  const tileP = tiled.map(async (i) => {
    const set = await loadSurfaceTiles(p.base, sections[i], () => fit[i].params);
    releaseTiles(set, waitHolder);
    settled();
    return set;
  });
  const imgP = imaged.map(async (i) => {
    const file = fileOf(i);
    if (!file) return null;
    const im = new Image();
    im.src = `${p.base}/${file}`;
    let out = im;
    try {
      await im.decode();
    } catch {
      out = null;
    }
    settled();
    return out;
  });
  const [tileSetsOut, imgsOut] = await Promise.all([Promise.all(tileP), Promise.all(imgP)]);
  const layerTiles = layerDefs.map(() => null);
  const layerImgs = layerDefs.map(() => null);
  tiled.forEach((i, k) => (layerTiles[i] = tileSetsOut[k]));
  imaged.forEach((i, k) => (layerImgs[i] = imgsOut[k]));
  completeStage(entry, 'pack');
  return {
    pack: p.meta,
    transform: p.transform,
    img: layerImgs.length ? layerImgs[0] : null,
    layerImgs,
    layerTiles: layerTiles.some(Boolean) ? layerTiles : null,
    doors: await doorGeomP,
  };
}

// readEventDocs — the three event-document reads of ONE match: the
// card-visibility connection rows, the flash-white blind rows with their
// narrow duration side channel, and the canvas chat. Both the connection and
// the blind rows come from the rows stream (keyed by events.seq); the blind
// durations and the chat come from events.json.
//
// Exported because the derivation has exactly ONE home: a live analysis
// rewrite replaces rows.json and events.json (library.RewriteReplayRounds),
// and Replay re-applies these three through the SAME read rather than a
// second copy of it (Replay's spectra:analysis-done refresh).
// Same fail-soft defaults as the view had (any failure → [] → no overlay,
// no chat, every card visible — never a load error).
export async function readEventDocs(id) {
  const docP = loadEventStream(id);
  const rowsP = loadRowsStream(id);
  const [connRows, blinds, chatLines] = await Promise.all([
    // Control rows: presence (connect/disconnect) AND re-assumption
    // (bot_takeover) — the card-visibility rule and the coverage window.
    rowsP.then((rows) => (rows || []).filter((r) => CONNECTION_KINDS.has(r.kind))),
    (async () => {
      const [rows, doc] = await Promise.all([
        rowsP.then((all) => (all || []).filter((r) => r.kind === 'blind')),
        docP,
      ]);
      return { rows: rows || [], durs: blindDurationsOf(doc) };
    })(),
    docP.then((doc) => chatRowsOf(doc)),
  ]);
  return { connRows: connRows || [], blinds, chatLines };
}

// readEvents is readEventDocs behind the stage ledger: the preload bundle's
// events stage completes when the reads settle.
async function readEvents(id, entry) {
  const docs = await readEventDocs(id);
  completeStage(entry, 'events');
  return docs;
}

// PREFS ARE DELIBERATELY NOT BUNDLED (the load-time reads stay in
// Replay's load()): kvstore writes emit NO flush event, so anything
// memoized here would serve a volume/skip-freeze change
// made in Settings AFTER this preload — stale, with no refresh path.
// The pre-preload semantics were "read at load time" and they are
// preserved exactly: Replay starts them as ONE Promise.all alongside
// the bundle await, so they stay concurrent with it (never a serialized
// stage of the click path) while always reading the CURRENT store.
// 'prefs' is therefore gone from the ledger — the indicator must only
// ever name work this module is doing.
