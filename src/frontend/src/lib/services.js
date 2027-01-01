// Thin async wrappers over the generated bindings + event glue.
//
// Event subscription: @wailsio/runtime 3.1.0 exposes the event API on the
// `Events` namespace — `Events.On(name, cb)` returns an unsubscribe fn and
// the callback receives a WailsEvent `{name, data}` (the Go payload lives
// in `.data`). There is no `EventsOn`/`EventsOff` in v3.
import { Events, System } from '@wailsio/runtime';
import * as S from './strings/index.js';
import {
  AnnotationService,
  AppService,
  MetricsService,
  QueryService,
  PlatformService,
  LibraryService,
  MatchService,
  AnalyticsService,
  ProfileService,
  MapService,
  VoiceService,
  MapPackService,
  IconService,
  SoundService,
  DialogService,
  ExportService,
  ComponentService,
  ZoneService,
  UtilityService,
  UserKindService,
  VoiceNoteService,
} from '../../bindings/github.com/ChristianWSmith/spectra';
import { KVStoreService } from '../../bindings/github.com/wailsapp/wails/v3/pkg/services/kvstore';
import { resetIconManifest } from './replay/icons.js';
import { resetSoundManifest } from './replay/sfx.js';
import { createRunOrder, createRunPoller } from './assetrunorder.js';
import { createMetricValueDrainer } from './metricvaluedrainer.js';
import { LIVE_OWNER } from './componentruntime/owner.js';
import { mapIdFromName } from './maps.js';
// Background-work aggregation (the floating indicator): THE one source
// wrapper runWork — see lib/workstate.svelte.js for the module contract
// and the source list. The deliberate ⇄ cycle with this file is documented
// there (neither side calls across at module-eval time).
import { runWork } from './workstate.svelte.js';
import { gateComponentSave, refusalText } from './componentruntime/savegate.js';
import { builtinSourceDir } from './componentbuiltins.js';
import { HEAT_BUILTIN_ZONE_SQL, sideloadDef } from './heatkinds.js';

// --- Error text ---------------------------------------------------------------
// The one errText: normalizes a Go/binding rejection (Error, string, null)
// into the short message every view shows in its error slot. Import this
// instead of writing a local copy.

export function errText(e) {
  if (e == null) return 'unknown error';
  if (typeof e === 'string') return e;
  return e.message || String(e);
}

// --- Read-through cache (transparent) ---------------------------------------
// One canonical cache for the repeated single-match/library reads:
// getMatch, getMatches, getRounds, getScoreboard, listMatches, getMatchSummary,
// getTeamNames. Views call the exported functions as usual —
// the cache lives inside them, keyed by (method, args), so per-argument
// freshness falls out of the key (Match's sort-driven GetScoreboard
// refetches pass different args -> different entries) and fetch-on-
// activate laziness is unchanged (a cache hit just resolves faster).
//
// Invalidation: EVERY spectra:* event that carries a DATA change flushes
// the whole cache (the payloads never change what we key on, so a full
// flush is the safe, simple rule):
//   spectra:library-changed - any view backed by the matches/jobs tables
//   spectra:job-done        - import/reprocess/cancel outcome
//   spectra:job-progress    - parse/store progress (data lands mid-stream)
//   spectra:files-dropped   - import kickoff (its own events may lag the
//                             call site's refetch)
//   spectra:metric-done     - the metric DATA change (stored
//                             metric_values rows were replaced by a read
//                             that computed them — design §5's flush;
//                             metricprogress.go emits it on every read
//                             that reported progress)
//   spectra:zone-sets-changed - a zone-set write committed (the
//                             editor's saves, a re-extraction's rewritten
//                             sets, a plugin's sets): the zone sets are
//                             read here (GetActiveZoneSet) and the
//                             zone-touching metrics are marked behind in
//                             the write's own transaction, so this flush joins
//                             the rest — activezones.svelte.js listens to the
//                             SAME event and drops the active-zone meta
//                             cache with it, keeping a panel's labels and
//                             its values on one set
// The progress-only exceptions: spectra:asset-progress (Settings' CS2-asset
// extraction), spectra:heatmap-progress (Heatmaps' generate),
// spectra:analysis-progress (a re-run's start note) and
// spectra:metric-progress (the metric k/N feed — it changes no row; the
// rows land at metric-done)
// change no row — they are NOT in the listener list
// below and never flush; each reaches only its own chip.
// Mutating wrappers (deleteMatch/importPaths/reprocess/setAnalysisConfig)
// also invalidate on success: DeleteMatch emits no event at all, and the
// event round-trip for the others can land AFTER the call site's own
// refetch - invalidating inside the wrapper closes that race without any
// call-site change. setAnalysisConfig belongs because the config VALUES
// are inputs to reads (the save moves the published analysis
// fingerprints, and the cached
// stored-metric value reads plus the library's behind facet compare
// against them): a save with no re-run changes what
// those reads return and emits no event of its own, so without this
// flush a rules edit served stale Combat/profile numbers until some
// unrelated spectra:* event.
// recomputeAll deliberately left that group: it SUBMITS a background
// compute and resolves at submission, so its invalidation rides
// spectra:analysis-done — completion, not submission (listener beside the
// wrapper below).
// Exported for the explicit cases a view knows about before refetching.
// Stale-while-revalidate. Each entry keeps its last good value. invalidate() only marks entries stale:
// the next read of a stale entry refetches (its result replaces the value), and a refetch that fails keeps
// the last value for the next attempt. Nothing is emptied, so a refresh never leaves a read without data.
const readCache = new Map(); // "Method:JSON(args)" -> { p, value, has, stale }
const READ_CACHE_MAX = 256; // bounded: library search spawns one entry per query

export function invalidate() {
  for (const e of readCache.values()) e.stale = true;
}

function cachedRead(method, args, fn) {
  const key = method + ':' + JSON.stringify(args);
  const prev = readCache.get(key);
  if (prev && !prev.stale) return prev.p;
  let p;
  try {
    p = Promise.resolve(fn());
  } catch (e) {
    p = Promise.reject(e);
  }
  const entry = { p, value: prev ? prev.value : undefined, has: prev ? prev.has : false, stale: false };
  readCache.set(key, entry);
  // Bounded FIFO: drop the oldest entry (Map preserves insertion order).
  if (readCache.size > READ_CACHE_MAX) readCache.delete(readCache.keys().next().value);
  // Attaching the handlers also marks the shared promise handled for both callers.
  p.then(
    (v) => {
      if (readCache.get(key) === entry) {
        entry.value = v;
        entry.has = true;
      }
    },
    () => {
      // A failed refetch keeps the last good value (stale, so the next read tries again); with no value
      // yet, the entry goes and the next read retries.
      if (readCache.get(key) !== entry) return;
      if (entry.has) entry.stale = true;
      else readCache.delete(key);
    },
  );
  return p;
}

// The invalidation listeners register once per process (module load);
// Events.On returns an unsubscribe we intentionally keep for the app's
// lifetime - services.js is a singleton.
for (const evt of [
  'spectra:library-changed',
  'spectra:job-done',
  'spectra:job-progress',
  'spectra:files-dropped',
  'spectra:metric-done',
  'spectra:zone-sets-changed',
]) {
  Events.On(evt, () => invalidate());
}

// --- AppService ---------------------------------------------------------------

export function getVersion() {
  return metricValues.readRecordIn('library', 'GetVersion', {}, () => AppService.GetVersion());
}

// Settings → About → Check for Updates. The check always reports an outcome
// in the update dialog (UpdateDialog.svelte), which opens on its 'checking'
// state. Go owns the state (updatecheck.go); these are its actions.
export function checkForUpdateNow() {
  return AppService.CheckForUpdateNow();
}

export function getUpdateState() {
  return metricValues.readRecordIn('library', 'GetUpdateState', {}, () => AppService.GetUpdateState());
}

export function installUpdate() {
  return AppService.InstallUpdate();
}

export function cancelUpdate() {
  return AppService.CancelUpdate();
}

export function restartForUpdate() {
  return AppService.RestartForUpdate();
}

export function skipUpdateVersion() {
  return AppService.SkipUpdateVersion();
}

// onUpdateState subscribes to the update dialog's state snapshots; returns
// the unsubscribe fn.
export function onUpdateState(callback) {
  return onEvent('spectra:update-state', callback);
}

// --- Shutdown (the write-back drain) -----------------------------------------
// The quit gate (Go) cancels a quit it cannot decide at once, drains the
// write-back journal, and reports through these two events. SavingDialog is
// their only consumer: spectra:saving opens the modal (no payload),
// spectra:saving-error {message} switches it to its halted-writer state.
export function onSaving(callback) {
  return onEvent('spectra:saving', callback);
}

export function onSavingError(callback) {
  return onEvent('spectra:saving-error', callback);
}

// quitAnyway forces the quit after a failed drain (the gate's QuitAnyway).
// It returns a promise so the dialog can surface a rejection through
// errText: until the Go binding is regenerated the call rejects with the
// missing-method error instead of vanishing silently, and once it lands the
// same line is the Go error path.
export function quitAnyway() {
  return Promise.resolve().then(() => AppService.QuitAnyway());
}

// --- LibraryService -----------------------------------------------------------

export function importDialog() {
  return LibraryService.ImportDialog();
}

export function importPaths(paths) {
  return LibraryService.ImportPaths(paths).then((r) => {
    invalidate();
    return r;
  });
}

// normFilter is the ONE normalization of the structured facet object the
// store's MatchListFilter takes ({map, player, behind} — ANDed with each
// other and with the free-text query server-side). Normalized to ALL keys
// so equivalent filters share one cache entry; callers that only want the
// plain list pass nothing. behind selects the matches behind the current
// analysis rules (ready AND a derivation stamp that is not current — see
// store.MatchListFilter): it flows through the shared matchListWhere like
// every other facet, so list, page window and count can never disagree
// about who is behind.
function normFilter(filter) {
  return {
    map: (filter && filter.map) || '',
    player: (filter && filter.player) || '',
    behind: !!(filter && filter.behind),
  };
}

// The Library UI exposes ONLY the facets now (the free-text box was
// removed), so the view passes query '' — the parameter stays here so
// the binding/API keeps its shape.
export function listMatches(query, sortKey, desc, filter) {
  const f = normFilter(filter);
  return recordIn('library', 'ListMatches', [query, sortKey, desc, f], { query, sortKey, desc, filter: f }, () =>
    LibraryService.ListMatches(query, sortKey, desc, f),
  );
}

// listMatchesPage is the Library list's keyset window ("Load more"): the
// same query/sortKey/desc/filter contract as listMatches, but ONE window
// of `limit` rows strictly after `afterID` (0 = the first window),
// returned as {rows, hasNext, rosters}. `rosters` carries the per-match
// human players the Matchup column synthesizes `team_<player>` names from
// (rows whose extract recorded no clan name), so a list load is ONE IPC
// call — the pre-pagination view fetched a scoreboard PER such row. The
// whole window is one read-cache entry (no per-row keys), flushed with
// the rest on every spectra:* data event; listMatches stays unbounded
// for its whole-library readers (import dedupe, MatchPicker, Settings).
export function listMatchesPage(query, sortKey, desc, afterID, limit, filter) {
  const f = normFilter(filter);
  return recordIn(
    'library',
    'ListMatchesPage',
    [query, sortKey, desc, afterID, limit, f],
    { query, sortKey, desc, afterID, limit, filter: f },
    () => LibraryService.ListMatchesPage(query, sortKey, desc, afterID, limit, f),
  );
}

// countMatches counts the rows listMatches would return for the same
// query+filter — the honest "N" behind a facet (a {behind: true} count is
// the matches behind the current analysis rules). Same store.MatchListFilter
// and the same matchListWhere spelling as the list and the page window
// (all three ride normFilter), so the count can never drift from them.
// Read-cached like the list it mirrors: every spectra:* data event, a
// setAnalysisConfig save and spectra:analysis-done flush it with the rest.
export function countMatches(query, filter) {
  const f = normFilter(filter);
  return recordIn('library', 'CountMatches', [query, f], { query, filter: f }, () =>
    LibraryService.CountMatches(query, f),
  );
}

// listMapNames returns the distinct map names present in the library
// (A→Z, blanks omitted) — the suggestion source for the Library's map
// facet (store.ListMapNames). Read-cached like listMatches: a fresh
// import flushes the cache through the spectra:* listeners above.
export function listMapNames() {
  return recordIn('library', 'ListMapNames', [], {}, () => LibraryService.ListMapNames());
}

// The utility library's pins (UtilityService, store/utility_store.go). A pin is named by the
// triple the view listed it with: the match, the throw's tick, thrower and utility kind.
// The pins are library-wide (one list across every match, filtered by kind only), so the read
// takes the library record unit. The pin writes emit no spectra:* event, so each write flushes
// the read cache itself once it lands (the zone-set writes' pattern).
export function loadUtilityPins(kind) {
  const k = kind || '';
  return recordIn('library', 'ListUtilityPins', [k], { kind: k }, () => UtilityService.ListUtilityPins(k)).then(
    (rows) => rows || [],
  );
}
export async function pinUtility(matchId, throwTick, thrower, kind) {
  const out = await UtilityService.PinUtility(matchId, throwTick, thrower, kind);
  invalidate();
  return out;
}
export async function unpinUtility(matchId, throwTick, thrower, kind) {
  const out = await UtilityService.UnpinUtility(matchId, throwTick, thrower, kind);
  invalidate();
  return out;
}

// loadMapNames is the Maps pillar's map list: MapService.ListMaps, one summary per
// official map in the library ({map, matchCount, roundCount, latestPatch,
// latestImportedAt}), sorted by map id. Rows whose map is not a valid official id
// (maps.js mapIdFromName) are dropped defensively. This is the only place the
// Maps pillar fetches the list. Routed like listMapNames (the library record unit,
// read-cached and flushed by the spectra:* listeners), so a fresh import refreshes it.
export function loadMapNames() {
  return recordIn('library', 'ListMaps', [], {}, () => MapService.ListMaps()).then((rows) =>
    (rows || []).filter((r) => mapIdFromName(r.map)),
  );
}

// matchNotesOnDelete reports what deleting the match would do to its notes: how many notes sit on it and
// whether another copy of the demo keeps them. The Library's delete confirm reads it first.
export function matchNotesOnDelete(id) { return LibraryService.MatchNotesOnDelete(id); }

// deleteMatch removes a match's extracted data; deleteDemo also removes
// Spectra's OWN copy of the demo file (a user's original is never deleted).
// Resolves to whether a demo file was actually removed from disk.
export function deleteMatch(id, deleteDemo) {
  return LibraryService.DeleteMatch(id, deleteDemo).then((r) => {
    invalidate();
    return r;
  });
}

// evictDemoCopy frees Spectra's own copy of a match's demo — the Library
// row's "Free copy" — and resolves to the bytes reclaimed (0 when there
// was no copy: evicting twice is not an error). The match, its sidecars
// and the stored source file are never touched, so nothing about the
// saved data changes; the row's copyState re-derives from the filesystem
// on the next list load.
export function evictDemoCopy(id) {
  return LibraryService.EvictDemoCopy(id).then((r) => {
    invalidate();
    return r;
  });
}

export function reprocess(id) {
  return LibraryService.Reprocess(id).then((r) => {
    invalidate();
    return r;
  });
}

// cancelJob cancels a queued or running job — the Library row action
// (Cancel on a running parse, Remove on a queued one; Go decides which
// via store.CancelJob + the worker's skip). It emits spectra:job-done /
// spectra:library-changed itself, so a refetch follows either way; the
// wrapper invalidates like the other mutators to close the same race.
export function cancelJob(id) {
  return LibraryService.CancelJob(id).then((r) => {
    invalidate();
    return r;
  });
}

// listJobs is the jobs table's listing (200 most recent, newest first).
// Read-cached through the SAME cachedRead as every other read here — no
// second cache: everything that can change a job row already flushes it
// (spectra:job-progress while a job runs, spectra:job-done at its terminal
// transition, spectra:library-changed for the rows a job writes through),
// and the wrappers that CREATE or cancel jobs (importPaths / reprocess /
// cancelJob) invalidate on success, so an entry can never outlive the
// change that matters. Caching is also what makes the boot warm useful:
// App fires this read before the first paint when the boot route is the
// Library (App.svelte), and the Library view's own mount then awaits the
// SAME in-flight promise instead of a second round trip.
export function listJobs() {
  return recordIn('library', 'ListJobs', [], {}, () => LibraryService.ListJobs());
}

// --- Import dirs (Settings → "Import dirs") --------------------------------
// The Library lists .dem/.dem.zst files under these import dirs with a
// one-click Import. Deliberately NOT read-cached: an import-dir edit in
// Settings must show up on the next scan (the expensive part — hashing
// demo files — is cached Go-side by path+size+mtime, so a repeat scan
// costs a walk of stats).

export function getDemoDirs() {
  return metricValues.readRecordIn('library', 'GetDemoDirs', {}, () => LibraryService.GetDemoDirs());
}

export function setDemoDirs(dirs) {
  return LibraryService.SetDemoDirs(dirs);
}

export function resetDemoDirs() {
  return LibraryService.ResetDemoDirs();
}

// chooseDemoDir opens the native folder picker; resolves to "" on cancel.
export function chooseDemoDir() {
  return LibraryService.ChooseDemoDir();
}

// getDemoCopyOnImport is the "copy demos into Spectra's data folder on
// import" toggle (Settings → Import dirs). Unset/corrupt reads as ON —
// copying is the default. Go decides per job (library.Options.CopyEnabled),
// so the setting applies to queued jobs too.
export function getDemoCopyOnImport() {
  return metricValues.readRecordIn('library', 'GetDemoCopyOnImport', {}, () => LibraryService.GetDemoCopyOnImport());
}

export function setDemoCopyOnImport(copy) {
  return LibraryService.SetDemoCopyOnImport(copy);
}

// getParallelWork is Settings' "Parallel work" control read: {value,
// max} — value is the size of the ONE shared work-token budget (how
// many heavy background tasks — imports, rules re-runs, asset
// extraction — run at once), max this machine's ceiling
// (budget.MachineTokens on the Go side — the detected hardware
// parallelism, the control's 1..max range; the frontend never guesses
// either number). Go resizes the live budget on set, so a change
// applies to work already queued or waiting.
export function getParallelWork() {
  return metricValues.readRecordIn('library', 'GetParallelWork', {}, () => LibraryService.GetParallelWork());
}

export function setParallelWork(n) {
  return LibraryService.SetParallelWork(n);
}

// getMemoryHeadroom is Settings' "Memory headroom" control read:
// {value, max} — value is how many MB of system free memory must
// remain before background work is allowed to START (0 = the gate is
// off), max the ceiling the control can offer. Go stores the pref in
// bytes (the gate's unit) and converts at the service boundary
// (MB⇄bytes), so the frontend only ever speaks MB. Go re-gates the
// live budget on set, so a change applies to work already held — no
// restart.
export function getMemoryHeadroom() {
  return metricValues.readRecordIn('library', 'GetMemoryHeadroom', {}, () => LibraryService.GetMemoryHeadroom());
}

export function setMemoryHeadroom(mb) {
  return LibraryService.SetMemoryHeadroom(mb);
}

// getFirstReserve is Settings' "First-job reserve" control read: {value,
// max} in MB, the same shape and ceiling as the memory headroom. The
// reserve is the extra free memory a map drawing needs on top of the
// headroom before it starts beside another one (until one is measured);
// Go applies a change to the live budget at once.
export function getFirstReserve() {
  return metricValues.readRecordIn('library', 'GetFirstReserve', {}, () => LibraryService.GetFirstReserve());
}

export function setFirstReserve(mb) {
  return LibraryService.SetFirstReserve(mb);
}

// listDemoFiles scans the configured import dirs; rows are demos NOT
// already in the library (recognised imports are omitted, newest first),
// so deleting the match brings its file back on the next scan. Wrapped
// with runWork: the walk/stat/hash is background work the floating
// indicator shows (the scan's own spectra:scan-progress is progress-only,
// never a begin signal — the call itself is the begin).
export function listDemoFiles() {
  return runWork('scan', metricValues.readRecordIn('library', 'ListDemoFiles', {}, () => LibraryService.ListDemoFiles()));
}

// deleteDemoFile removes a demo file from disk — the import-dir row's
// "Delete from disk" action, always behind a confirmation dialog. The
// backend refuses anything that is not a .dem/.dem.zst file under a
// configured import dir (never the app's data dir, never a match's stored
// path), so this cannot delete an arbitrary path.
export function deleteDemoFile(path) {
  return LibraryService.DeleteDemoFile(path);
}

// getContentNotices returns a match's content notices ({kind, name, missing}):
// the map, firearms and grenades Spectra cannot fully use. Evaluated on every
// read against the current CS2 data (models.EvaluateContent), never stored.
export function getContentNotices(id) {
  return metricValues.readRecordIn('match:' + id, 'GetContentNotices', {}, () => LibraryService.GetContentNotices(id));
}

// getWarnings returns the match-warnings PAGE: {messages, total} — the
// messages are the store's fetch-capped window (seq order), total is
// the match's full warning count (the honest number the view's cap
// line states).
export function getWarnings(id) {
  return metricValues.readRecordIn('match:' + id, 'GetWarnings', {}, () => LibraryService.GetWarnings(id));
}

export function getDataInfo() {
  return metricValues.readRecordIn('library', 'GetDataInfo', {}, () => LibraryService.GetDataInfo());
}

// freeAllDemoCopies sweeps Spectra's managed copy dir (Settings → Data's
// "Free all demo copies") and resolves to the bytes reclaimed. Callers
// gate on pending jobs first — an import mid-copy would land its file
// after the sweep — and confirm before calling; matches, sidecars and
// your original files are never in scope.
export function freeAllDemoCopies() {
  return LibraryService.FreeAllDemoCopies().then((r) => {
    invalidate();
    return r;
  });
}

// --- MatchService -------------------------------------------------------------

export function getMatch(id) {
  return recordRead('GetMatch', [id], id, {}, () => MatchService.GetMatch(id));
}

// getMatches is the batch header read: one row per id that exists, in input order (the Go
// MatchService.GetMatches owns the skip rule). One call for a panel's whole match list. It is a
// library-unit whole-record read: the id list is the cache key (cachedRead's outer layer) and the
// drainer scope's argument, so two id lists, even two orders of one set, never share a result.
export function getMatches(ids) {
  const list = Array.from(ids || []);
  return recordIn('library', 'GetMatches', list, { ids: list }, () => MatchService.GetMatches(list));
}

export function getScoreboard(id, sortKey, desc) {
  return recordRead('GetScoreboard', [id, sortKey, desc], id, { sortKey, desc }, () =>
    MatchService.GetScoreboard(id, sortKey, desc),
  );
}

export function getRounds(id) {
  return recordRead('GetRounds', [id], id, {}, () => MatchService.GetRounds(id));
}

// getMatchSummary returns ONE match's summary row — the same JSON shape
// as one element of ListMatches (models.MatchSummary) — so a view that
// only needs one match's header/team names never pulls the whole
// library list.
export function getMatchSummary(id) {
  return recordRead('GetMatchSummary', [id], id, {}, () => MatchService.GetMatchSummary(id));
}

// getTeamNames returns {ct, t} for one match — the demo's clan names
// when recorded, else the synthesized team_<player> fallbacks (Go side;
// the JS twin is lib/teams.js).
export function getTeamNames(id) {
  return recordRead('GetTeamNames', [id], id, {}, () => MatchService.GetTeamNames(id));
}

// --- Replay sidecar meta ------------------------------------------------------
// Bulk position bytes do NOT ride the bindings (base64-inflated); the Replay
// view fetches them from HTTP /api/sidecar/<matchId>/positions directly.

// getReplayMeta is the replay's meta, read from the sidecar alone: meta.json
// (its own HTTP route, no drainer) carries the frames, sample and tick rates,
// the slot table and colours, the roster, the map, side switches, team names
// and the round rows. A match without a sidecar, or a sidecar that lacks
// those facts (the analysis is still pending), is hasSidecar false: the replay shows its
// no-sidecar state, and nothing falls back to the database. The players follow
// the sidecar slot table (colour when recorded), then the rest of the roster
// ordered by name then steam id.
export async function getReplayMeta(id) {
  const sc = await fetchSidecarMeta(id);
  const meta = {
    matchId: id,
    tickRate: 0,
    sampleRate: 0,
    frames: 0,
    hasSidecar: false,
    players: [],
    map: '',
    sideSwitches: 0,
    mpMaxRounds: null,
    teamNames: null,
    rounds: [],
  };
  if (!sc || !Array.isArray(sc.roster) || !Array.isArray(sc.rounds)) return meta;
  meta.hasSidecar = true;
  meta.frames = sc.frames;
  meta.sampleRate = sc.sampleRate;
  if (sc.tickRate > 0) meta.tickRate = sc.tickRate;
  // The match timeline length (the voice clock's end): exportHost turns it into
  // matchEndTick so no voice window is requested at or past the match end.
  if (sc.durationTicks > 0) meta.durationTicks = Number(sc.durationTicks);
  meta.map = sc.map || '';
  meta.sideSwitches = sc.sideSwitches || 0;
  // The regulation length (mp_maxrounds): null when the demo did not carry it (no separators drawn).
  meta.mpMaxRounds = Number.isInteger(sc.mpMaxRounds) && sc.mpMaxRounds > 0 ? sc.mpMaxRounds : null;
  meta.teamNames = sc.teamNames || null;
  meta.rounds = sc.rounds;
  const bySteam = new Map(sc.roster.map((r) => [r.steamId, r]));
  const colors = sc.playerColors || [];
  (sc.players || []).forEach((steamId, slot) => {
    const p = { steamId, name: '', side: '', isBot: false };
    const row = bySteam.get(steamId);
    if (row) {
      bySteam.delete(steamId);
      p.name = row.name;
      p.side = row.side;
      p.isBot = row.isBot;
    }
    if (slot < colors.length) p.color = colors[slot];
    meta.players.push(p);
  });
  const rest = [...bySteam.values()].sort((a, b) => {
    if (a.name !== b.name) return a.name < b.name ? -1 : 1;
    return a.steamId < b.steamId ? -1 : a.steamId > b.steamId ? 1 : 0;
  });
  for (const r of rest) meta.players.push({ steamId: r.steamId, name: r.name, side: r.side, isBot: r.isBot });
  return meta;
}

// fetchSidecarMeta reads the sidecar's meta.json through its HTTP route. The route
// answers 404 when the match has no sidecar (null here), and any other failure
// throws, as the Go composition did. Steam ids are uint64 in the file and would
// round in JSON.parse, so the players array is quoted before parsing.
async function fetchSidecarMeta(id) {
  const res = await fetch(`/api/sidecar/${id}/meta`);
  if (res.status === 404) return null;
  // 409: the match's replay data was written in another sidecar format. The
  // replay shows this plain message in place of its stage.
  if (res.status === 409) throw new Error(`${S.replay.sidecarFormatVersion} ${S.replay.sidecarFormatUpdate}`);
  if (!res.ok) throw new Error(`replay meta unavailable (HTTP ${res.status})`);
  const text = await res.text();
  return JSON.parse(text.replace(/("players"\s*:\s*\[)([^\]]*)\]/, (_, head, body) => `${head}${body.replace(/\d+/g, '"$&"')}]`));
}

// --- OS theme -------------------------------------------------------------------
// systemIsDark asks the OS (System.IsDarkMode: the desktop portal on Linux, the registry on
// Windows). It rejects when the runtime is unavailable; theme.js then keeps the media query's answer.
export function systemIsDark() {
  return System.IsDarkMode();
}

// onSystemThemeChanged calls back when the OS theme changes (Events.Types.Common.ThemeChanged).
// Returns the unsubscribe fn.
export function onSystemThemeChanged(callback) {
  return Events.On(Events.Types.Common.ThemeChanged, () => callback());
}

// --- Events -------------------------------------------------------------------

// onEvent subscribes to a Wails event; returns an unsubscribe fn (safe to
// return from a Svelte $effect cleanup).
export function onEvent(name, callback) {
  return Events.On(name, (ev) => callback(ev && ev.data));
}

// --- Job-progress store -------------------------------------------------------
// Tiny store the Library subscribes to: keyed by jobId, holds the latest
// {jobId, stage, progress, matchId} from spectra:job-progress. job-done
// removes the entry. Views read it via subscribeJobProgress.

const jobProgress = new Map(); // jobId -> payload
const jobSubs = new Set();
let jobEventsOn = false;

function emitJobs() {
  const snapshot = new Map(jobProgress);
  for (const fn of jobSubs) fn(snapshot);
}

function ensureJobEvents() {
  if (jobEventsOn) return;
  jobEventsOn = true;
  Events.On('spectra:job-progress', (ev) => {
    const d = ev && ev.data;
    if (d && d.jobId != null) {
      jobProgress.set(d.jobId, d);
      emitJobs();
    }
  });
  Events.On('spectra:job-done', (ev) => {
    const d = ev && ev.data;
    if (d && d.jobId != null) {
      jobProgress.delete(d.jobId);
      emitJobs();
    }
  });
}

// subscribeJobProgress registers cb with the current snapshot immediately and
// on every change; returns an unsubscribe fn ($effect cleanup).
export function subscribeJobProgress(cb) {
  ensureJobEvents();
  jobSubs.add(cb);
  cb(new Map(jobProgress));
  return () => jobSubs.delete(cb);
}

// --- Work-hold store ----------------------------------------------------------
// The background-work gate's held-job count, published by Go on
// budget.EventWorkHold ("spectra:work-hold") — a job that is queued
// BECAUSE system memory is at/below the user's headroom setting, as
// opposed to a job merely waiting its turn. Same store shape as
// jobProgress: one process-lifetime subscription, immediate snapshot,
// notify on CHANGE only (Go publishes on 0<->N and count transitions,
// never per tick). Payload is the count itself; an object {held} is
// accepted too so the shape can grow without a second wiring.
const workHoldSubs = new Set();
let workHold = 0;
let holdEventOn = false;

export function subscribeWorkHold(cb) {
  if (!holdEventOn) {
    holdEventOn = true;
    Events.On('spectra:work-hold', (ev) => {
      const d = ev && ev.data;
      const n = typeof d === 'number' ? d : d && typeof d.held === 'number' ? d.held : 0;
      if (n === workHold) return;
      workHold = n;
      for (const fn of workHoldSubs) fn(workHold);
    });
  }
  workHoldSubs.add(cb);
  cb(workHold);
  return () => workHoldSubs.delete(cb);
}

// --- Encounter-build store ----------------------------------------------------
// spectra:encounter-build (AnalyticsService): one steady "analysing
// visibility" state for a recompute batch that rebuilds stale encounter
// windows, true at the batch's start and false when its last member
// finishes. Notify on change only; a payload {active} is the only shape.
const encounterBuildSubs = new Set();
let encounterBuildActive = false;
let encounterBuildOn = false;

export function subscribeEncounterBuild(cb) {
  if (!encounterBuildOn) {
    encounterBuildOn = true;
    Events.On('spectra:encounter-build', (ev) => {
      const d = ev && ev.data;
      const on = !!(d && d.active);
      if (on === encounterBuildActive) return;
      encounterBuildActive = on;
      for (const fn of encounterBuildSubs) fn(encounterBuildActive);
    });
  }
  encounterBuildSubs.add(cb);
  cb(encounterBuildActive);
  return () => encounterBuildSubs.delete(cb);
}

// onJobDone / onLibraryChanged / onFilesDropped are the refresh triggers.
export function onJobDone(callback) {
  return onEvent('spectra:job-done', callback);
}

export function onLibraryChanged(callback) {
  return onEvent('spectra:library-changed', callback);
}

// onAnalysisDone — one background recompute's outcome for ONE match
// ({matchId, error} — AnalysisDoneEvent). library-changed does NOT carry it:
// it fires on import/reprocess and on failure flips, never on a successful
// recompute, so a surface holding per-match derived data (Replay's sidecar
// docs) needs this completion signal beside the library trigger.
export function onAnalysisDone(callback) {
  return onEvent('spectra:analysis-done', callback);
}

// files-dropped payload: {files: string[]} — only reaches JS when the
// pointer is over an element with data-file-drop-target (or a descendant).
export function onFilesDropped(callback) {
  return onEvent('spectra:files-dropped', callback);
}

// onAssetProgress: per-item progress of the CS2 asset extractors —
// {family, stage, done, total} (family: 'map-packs' | 'icons' | 'sounds';
// all three are emitted from Go through the one shared emitter in
// mappackservice.go, gated per step by lib/assets.js assetFamilyForStep).
// Progress only: it flushes nothing, so it stays out of the read-cache
// invalidation list at the top of this file.
export function onAssetProgress(callback) {
  return onEvent('spectra:asset-progress', callback);
}

// onAssetRun: the CS2 extraction run's state (Go assetRunSnapshot: active,
// fraction, items, and run and seq for the order). cb gets each snapshot that
// is not older than the newest one seen (assetrunorder.js). Events are the fast
// path; while a run is active the page also polls the getter (createRunPoller),
// because Wails queues events at idle priority on Linux and a busy window can
// starve them. The getter's answer at subscribe time shows a view opened mid-run;
// null means no run.
const runOrder = createRunOrder();
const runSubs = new Set(); // { cb, got }: got = the subscriber has a state
let runEventsOn = false;
let pollHolds = 0; // calls that hold the poll while their run goes

function publishRun(snap) {
  for (const sub of runSubs) {
    sub.got = true;
    sub.cb(snap);
  }
  if (snap.active && runSubs.size) runPoller.start();
}

// The poll: one getter request at a time, the next scheduled after the answer.
// The request remembers the newest snapshot it was sent against: a "no run"
// answer closes the page's active run only if no event arrived since.
const runPoller = createRunPoller({
  read: async () => {
    const before = runOrder.newest();
    return { snap: await MapPackService.AssetRun(), before };
  },
  onAnswer: ({ snap, before }) => {
    if (snap) {
      const shown = runOrder.accept(snap);
      if (shown) publishRun(shown);
      return;
    }
    const cur = runOrder.newest();
    if (cur && cur.active && cur === before) {
      const closed = runOrder.closeNewest();
      if (closed) publishRun(closed);
    }
    // A run a call holds keeps the poll: its first answer can predate the run's start.
    if (pollHolds === 0) runPoller.stop();
  },
});

function ensureRunEvents() {
  if (runEventsOn) return;
  runEventsOn = true;
  onEvent('spectra:asset-run', (snap) => {
    const shown = runOrder.accept(snap ?? null);
    if (shown) publishRun(shown);
  });
}

export function onAssetRun(callback) {
  ensureRunEvents();
  const sub = { cb: callback, got: false };
  runSubs.add(sub);
  Promise.resolve()
    .then(() => MapPackService.AssetRun())
    .then(
      (snap) => {
        const shown = runOrder.accept(snap ?? null);
        if (shown) publishRun(shown);
        else if (!sub.got) {
          sub.got = true;
          callback(null);
        }
      },
      () => {
        if (!sub.got) {
          sub.got = true;
          callback(null);
        }
      },
    );
  return () => {
    runSubs.delete(sub);
    if (runSubs.size === 0 && pollHolds === 0) runPoller.stop();
  };
}

// holdAssetRunPoll starts the poll for a call's run (redrawAllMaps, extractAllAssets). The
// returned release ends the hold; the poll stops then when no run is active or nobody listens.
export function holdAssetRunPoll() {
  pollHolds += 1;
  runPoller.start();
  let released = false;
  return () => {
    if (released) return;
    released = true;
    pollHolds -= 1;
    if (pollHolds === 0) {
      const cur = runOrder.newest();
      if (runSubs.size === 0 || !(cur && cur.active)) runPoller.stop();
    }
  };
}

// settleAssetRun runs once a call has returned (the run has ended on the Go side). The call's own
// answer carries the run's final snapshot (run, every row ended): it is accepted through the order,
// so the list shows the rows as Go ended them. Without it (a rejected call) the newest active run
// is closed, so a lost closing event never leaves the dialog locked. It never throws.
export async function settleAssetRun(final) {
  if (final) {
    const shown = runOrder.accept(final);
    if (shown) publishRun(shown);
    return;
  }
  const closed = runOrder.closeNewest();
  if (closed) publishRun(closed);
}

// --- AnalyticsService (M3) ---------------------------------------------------

export function getAnalysisConfig() {
  return metricValues.readRecordIn('library', 'GetAnalysisConfig', {}, () => AnalyticsService.GetAnalysisConfig());
}

// setAnalysisConfig saves the four loadout definitions (and the two
// scalar rules when present). The wrapper
// INVALIDATES on success like every other mutating wrapper (see the
// comment at the top of this file): a changed value moves the published
// analysis fingerprints,
// which is an input to the cached stored-metric value reads (fresh rows
// only) and the behind facet, SetAnalysisConfig emits no event, and without the
// flush a rules edit served stale Combat/profile numbers until an
// unrelated spectra:* event. The save NO-BUMP lives server-side
// (AnalyticsService.SetAnalysisConfig returns the current row untouched when the
// saved values are identical) — the caller reads the response's `changed`
// flag to tell a real save from a no-op; this wrapper never touches it.
export function setAnalysisConfig(cfg) {
  return AnalyticsService.SetAnalysisConfig(cfg).then((r) => {
    invalidate();
    return r;
  });
}

// getEquipmentCatalog is the extracted CS2 equipment price list behind
// the four loadout threshold controls: [{id, category, price}] where id
// is the canonical demoinfocs equipment string (the same space as the
// icon manifest's keys, so one id resolves both its price and its icon).
// It is a READ through the routed pattern the other library reads take:
// recordIn layers the shared read cache (cachedRead, the drainer's own
// outer layer — never called directly here) over the drainer's record
// kind, so the binding call sits in the fetch thunk where the drainer
// can serve it. Extraction changes it (prices are read off the extracted
// game files), and a successful extraction resets this cache through
// invalidate() — see the extractAll wrapper below. The editor's live
// total is computed from this list for display only; SetAnalysisConfig
// stays the validation authority.
export function getEquipmentCatalog() {
  return recordIn('library', 'GetEquipmentCatalog', [], {}, () => AnalyticsService.GetEquipmentCatalog());
}
// getGameSettings is the extracted CS2 game values (game_settings) by name: the loss bonus
// amounts and the HE blast reach (models.GameSettingKeys). A name that is absent is unknown.
// A READ through the routed pattern the other extracted-data reads take.
export function getGameSettings() {
  return recordIn('library', 'GetGameSettings', [], {}, () => AnalyticsService.GetGameSettings());
}
// Recompute SUBMITS a background recompute — Go (analyticservice.go
// RecomputeAll) returns as soon as the runs are queued, so the caller
// resolves at SUBMISSION and the compute keeps running behind it. The
// read cache is therefore NOT flushed here: flushing now would let the
// next read re-cache pre-compute rows and serve them stale once the
// compute lands. The invalidation moved to the spectra:analysis-done
// listener BELOW — completion, not submission (the ordering rule the old
// post-return invalidate() encoded).

// recomputeAll resolves the behind set SERVER-side (the button can never
// act on a stale client list), captures the config ONCE for the batch, and
// returns {submitted, skipped, total} at submission (submitted + skipped
// === total). NOT a flush point — submission changes no row; the per-match
// spectra:analysis-done events (listener below) flush as each member
// completes.
export function recomputeAll() {
  return AnalyticsService.RecomputeAll();
}

// spectra:analysis-done — a background recompute REPLACED a match's
// derived rows (a real data change), so it flushes the read cache exactly
// like the wrapper's old post-return invalidate() did. Registered once per
// process beside its wrapper (services.js is a singleton), deliberately as
// its own listener rather than an addition to the flush list above: that
// list stays the library/job-event block.
Events.On('spectra:analysis-done', () => invalidate());

// The per-match ANALYTICS family is read-cached like every other repeated
// read (Match warms getRoundClasses, getClutches and getKillTags from its
// mount effect — the Combat panels read the same getClutches/getKillTags
// entries through the read API, so one warm serves the tab that opens
// next; flush comes free from the listeners above).
// Two of these reads carry a staleness flag from the backend and resolve the
// TUPLE [rows, behind] instead of bare rows: getRoundClasses and getKillTags
// answer [rows, behind], where behind says that
// read's own analysis tables are not current for the match — informational
// (these reads never refuse; a report's refusal is the render path's job).
// getClutches keeps plain rows.
// The heatmap reads (getHeatmap, getHeatmapKD, getCareerHeatmap) are uncached too,
// by owner ruling A: each goes through the drainer's record kind, which dedupes
// one pass only, so a later pass calls the backend again.
// DATA-BOUNDARY-EXCEPTION-6 — The presence/heatmap raster buckets raw import facts into cells in the service — never stored, never freshness-tracked, shared with no other surface; declared in PRODUCT.md carve-out 1 (service bucketing).
export function getRoundClasses(matchId) {
  return recordRead('GetRoundClasses', [matchId], matchId, {}, () => AnalyticsService.GetRoundClasses(matchId));
}
export function getClutches(matchId) {
  return recordRead('GetClutches', [matchId], matchId, {}, () => AnalyticsService.GetClutches(matchId));
}
export function getKillTags(matchId, kind) {
  const k = kind || '';
  return recordRead('GetKillTags', [matchId, k], matchId, { kind: k }, () => AnalyticsService.GetKillTags(matchId, k));
}
export function getHeatmap(matchId, kind, filter) {
  return metricValues.readRecordIn(`match:${matchId}`, 'GetHeatmap', { kind, filter: filter || {} }, () =>
    AnalyticsService.GetHeatmap(matchId, kind, filter || {}),
  );
}
// A view's scope for a user kind: { kind: 'match', matchId } (the view's match), { kind: 'career',
// steamId, window, map, side } (the profile scope the career heatmap and zone reads take) or
// { kind: 'map', map } (one official map). The Go read resolves the scope's matches as the
// built-in read of the same scope does, and the statement's scope binds follow it.
export function userScope(scope) {
  return {
    kind: scope.kind,
    matchId: scope.matchId ?? 0,
    steamId: scope.steamId ?? '',
    window: scope.window ?? '',
    map: scope.map ?? '',
    side: scope.side ?? '',
  };
}
// A user heatmap kind (a component's extra kind, lib/heatkinds.js sideloadDef): the raw SQL is
// passed each call and never stored, so the read is uncached like the built-in heatmaps.
export function getUserHeatmap(scope, def, filter) {
  const s = userScope(scope);
  return metricValues.readRecordIn(`${s.kind}:${s.matchId}:${s.steamId}:${s.map}`, 'GetUserHeatmap', { scope: s, def, filter: filter || {} }, () =>
    UserKindService.GetUserHeatmap(s, def, filter || {}),
  );
}
// A user zones kind: per-zone rows the zone views read, one run over the scope. filter is the zone
// view's filter (the round range, player, team and floor): the statement reads the binds it uses.
export function getUserZoneValues(scope, def, filter) {
  const s = userScope(scope);
  const f = filter || {};
  return metricValues.readRecordIn(`${s.kind}:${s.matchId}:${s.steamId}:${s.map}`, 'GetUserZoneValues', { scope: s, def, filter: f }, () =>
    UserKindService.GetUserZoneValues(s, def, f),
  );
}
// The rows behind a region of a user heatmap (the region drill): one page of the positions rows the
// raster plots in the box. A polar kind lists both ends' rows, each naming its end. A row with a tick
// opens the replay; the rest are listed without it.
export function getUserHeatmapEvents(scope, def, filter, box, limit = 0, offset = 0) {
  const s = userScope(scope);
  const f = filter || {};
  return runWork(
    'heatmap',
    metricValues.readRecordIn(`${s.kind}:${s.matchId}:${s.steamId}:${s.map}`, 'GetUserHeatmapEvents', { scope: s, def, filter: f, box, limit, offset }, () =>
      UserKindService.GetUserHeatmapEvents(s, def, f, box, limit, offset),
    ),
  );
}
// The rows of one zone of a zones kind that declares an events statement: zone is the zone's dim
// ('<map>|<zone_key>'), and one page is returned.
export function getUserZoneEvents(scope, def, zone, filter, limit = 0, offset = 0) {
  const s = userScope(scope);
  const f = filter || {};
  return runWork(
    'heatmap',
    metricValues.readRecordIn(`${s.kind}:${s.matchId}:${s.steamId}:${s.map}`, 'GetUserZoneEvents', { scope: s, def, zone, filter: f, limit, offset }, () =>
      UserKindService.GetUserZoneEvents(s, def, zone, f, limit, offset),
    ),
  );
}
// The view filters a zones kind's statements read ('user' binds such as ':round_from'), sorted. A
// view offers only the filters listed here.
export function getUserZoneFilters(def) {
  return metricValues.readRecordIn('user-kind', 'UserZoneFilters', { def }, () => UserKindService.UserZoneFilters(def));
}
export function cancelUserKindRuns() {
  return UserKindService.CancelUserKindRuns();
}
export function getHeatmapKD(matchId, filter) {
  return metricValues.readRecordIn(`match:${matchId}`, 'GetHeatmapKD', { filter }, () =>
    AnalyticsService.GetHeatmapKD(matchId, filter),
  );
}
// getCareerHeatmap is the Profile's Positioning raster: one player's events over the
// career on ONE map (ProfileService.GetCareerHeatmap). Wrapped in runWork('heatmap') as
// the match generate is (the heatmap source is busy while it runs). map must be a map name.
// Uncached, drainer-routed (player unit), like getHeatmap.
export function getCareerHeatmap(steamId, window, map, side, kind, filter) {
  return runWork(
    'heatmap',
    metricValues.readRecordIn(`player:${steamId}`, 'GetCareerHeatmap', { window, map, side, kind, filter: filter || {} }, () =>
      ProfileService.GetCareerHeatmap(steamId, window, map, side, kind, filter || {}),
    ),
  );
}
// getCareerHeatmapEvents lists the events inside a world box of one career heatmap
// (ProfileService.GetCareerHeatmapEvents): the rows getCareerHeatmap plots for the same
// scope, admitted by the same rule. box is {minX, minY, maxX, maxY}; limit caps the page
// (backend default when 0) and offset skips that many of the ordered rows (the page window).
// Drainer-routed (player unit) and runWork('heatmap') like getCareerHeatmap.
export function getCareerHeatmapEvents(steamId, window, map, side, kind, filter, box, limit = 0, offset = 0) {
  return runWork(
    'heatmap',
    metricValues.readRecordIn(`player:${steamId}`, 'GetCareerHeatmapEvents', { window, map, side, kind, filter: filter || {}, box, limit, offset }, () =>
      ProfileService.GetCareerHeatmapEvents(steamId, window, map, side, kind, filter || {}, box, limit, offset),
    ),
  );
}
// getActiveZoneSet is the map's ACTIVE zone set (ZoneService.GetActiveZoneSet): the set the map
// uses (the user's choice, else the extracted set), or null when it has none. Drainer-routed (map
// unit, like getMapHeatmap). Reads go through activezones.svelte.js (loadActiveZoneMeta), which is the
// only caller; every zone-set write — the editor's, a re-extraction's, a plugin's — is announced
// as spectra:zone-sets-changed, which flushes this read through the listener set above and drops
// activezones.svelte.js's meta cache.
export function getActiveZoneSet(mapName) {
  return recordIn(`map:${mapName}`, 'GetActiveZoneSet', [mapName], {}, () => ZoneService.GetActiveZoneSet(mapName)).then(
    ([set, ok]) => (ok ? set : null),
  );
}
// getMapHeatmap is the Maps pillar's raster: one official map's events (or presence)
// pooled over ALL its ready matches, no window (MapService.GetMapHeatmap). side is
// all|t|ct. Wrapped in runWork('heatmap') and drainer-routed (map unit) like
// getCareerHeatmap, which it mirrors; uncached, by the same owner ruling.
export function getMapHeatmap(mapName, side, kind, filter) {
  return runWork(
    'heatmap',
    metricValues.readRecordIn(`map:${mapName}`, 'GetMapHeatmap', { side, kind, filter: filter || {} }, () =>
      MapService.GetMapHeatmap(mapName, side, kind, filter || {}),
    ),
  );
}
// getMapHeatmapEvents lists the events inside a world box of one map's heatmap
// (MapService.GetMapHeatmapEvents): the rows the raster plots, admitted by the same
// rule. box is {minX, minY, maxX, maxY}; limit caps the page (backend default when 0),
// offset skips that many of the ordered rows (the page window).
// Drainer-routed (map unit) and runWork('heatmap') like getMapHeatmap.
export function getMapHeatmapEvents(mapName, side, kind, filter, box, limit = 0, offset = 0) {
  return runWork(
    'heatmap',
    metricValues.readRecordIn(`map:${mapName}`, 'GetMapHeatmapEvents', { side, kind, filter: filter || {}, box, limit, offset }, () =>
      MapService.GetMapHeatmapEvents(mapName, side, kind, filter || {}, box, limit, offset),
    ),
  );
}
// getMatchHeatmapEvents lists the events inside a world box of one match
// (MatchService.GetMatchHeatmapEvents): the rows the match's own heatmap plots, admitted by
// the same rule. box is {minX, minY, maxX, maxY}; limit caps the page (backend default when
// 0), offset skips that many of the ordered rows. An unanalysed match gives an empty list.
// Drainer-routed (match unit) and runWork('heatmap') like getMapHeatmapEvents.
export function getMatchHeatmapEvents(matchId, kind, filter, box, limit = 0, offset = 0) {
  return runWork(
    'heatmap',
    metricValues.readRecordIn(`match:${matchId}`, 'GetMatchHeatmapEvents', { kind, filter: filter || {}, box, limit, offset }, () =>
      MatchService.GetMatchHeatmapEvents(matchId, kind, filter || {}, box, limit, offset),
    ),
  );
}
// The zone-value reads (zonevalues.go — the Positioning → Zones panels' data
// layer): mechanism-identical to the heatmap trio above. One HeatmapFilter
// predicate set admitted SERVER-side (round range, player, side at round,
// team, the floor's z band), fired only when the panel's Generate runs, no
// metric and no schema. Both grains ride every response — the per-subject rows
// and the subject "" all-players fold — so the panel picks its subject and
// never sums (View computation). Drainer-routed like the heatmaps (record kind:
// dedupe one pass only, uncached by the same owner ruling); busy state is the
// panel's own spectra.track, so no runWork source here.
// The built-in zone values run their statement in HEAT_BUILTIN_ZONE_SQL (lib/heatkinds.js) through the
// sideloaded zones read, so the statement the user reads is the one that runs. The Go zone reads
// (GetZoneValues and friends) are the parity reference the tests compare to.
function builtinZoneDef(kind) {
  const sql = HEAT_BUILTIN_ZONE_SQL[kind];
  if (!sql) throw new Error(`unknown zone type ${kind}`);
  return sideloadDef({ kind: 'zones', sql });
}
export function getZoneValues(matchId, kind, filter) {
  const scope = { kind: 'match', matchId };
  return metricValues.readRecordIn(`match:${matchId}`, 'GetZoneValues', { kind, filter: filter || {} }, () =>
    getUserZoneValues(scope, builtinZoneDef(kind), filter || {}),
  );
}
export function getCareerZoneValues(steamId, map, kind, filter) {
  const scope = { kind: 'career', steamId, window: 'all', map: map || 'all', side: 'all' };
  return metricValues.readRecordIn(`player:${steamId}`, 'GetCareerZoneValues', { map, kind, filter: filter || {} }, () =>
    getUserZoneValues(scope, builtinZoneDef(kind), filter || {}),
  );
}
export function getMapZoneValues(mapName, kind, filter) {
  const scope = { kind: 'map', map: mapName };
  return metricValues.readRecordIn(`map:${mapName}`, 'GetMapZoneValues', { kind, filter: filter || {} }, () =>
    getUserZoneValues(scope, builtinZoneDef(kind), filter || {}),
  );
}
// --- VoiceService (M4) -------------------------------------------------------
// Bulk PCM/WAV audio does NOT ride the bindings — it is fetched from the
// HTTP routes /api/sidecar/<id>/voice/pcm|wav (see replay/audio.js).
// The index reads are sidecar-only (meta.json and the voice index, never the
// database), so they take sidecarRead: the read cache with no drainer. Every
// spectra:* data event (import/reprocess) flushes them, so a reprocessed match
// never serves a stale listing or window map.

// sidecarRead is cachedRead for a read answered from the sidecar files. It stays
// off the drainer: the drainer is for database reads only.
function sidecarRead(method, args, fn) {
  return cachedRead(method, args, fn);
}

export function getVoicePresence(id) {
  return sidecarRead('GetVoicePresence', [id], () => VoiceService.GetVoicePresence(id));
}

export function getVoicePlayers(id) {
  return sidecarRead('GetVoicePlayers', [id], () => VoiceService.GetVoicePlayers(id));
}

export function getVoiceLanes(id, buckets) {
  const b = buckets || 180;
  return sidecarRead('GetVoiceLanes', [id, b], () => VoiceService.GetVoiceLanes(id, b));
}

// getVoiceIndex is the ONE match-load voice read: players + lane buckets +
// the engine's server-exact sparse-window map from a single index pass
// (buckets ≤ 0 → the Go default; windowTicks is the caller's window width
// — voiceWindowTicks, the engine's own).
export function getVoiceIndex(id, buckets, windowTicks) {
  return sidecarRead('GetVoiceIndex', [id, buckets, windowTicks], () =>
    VoiceService.GetVoiceIndex(id, buckets, windowTicks),
  );
}

// --- ProfileService (M3) -----------------------------------------------------

// Profile reads are read-cached too (item: profile cache): getProfile is
// the hover-warmed cheap read below, getCareerTrend's (steamId, metric)
// args become part of the key automatically — it stays CLICK-driven (only
// getProfile is prefetched on hover). listPlayers is the library-wide
// career list — per-query entries (each typed player search), same
// bounded-FIFO handling as the library-search entries above.
export function getProfile(steamId) {
  return recordIn(`player:${steamId}`, 'GetProfile', [steamId], {}, () => ProfileService.GetProfile(steamId));
}
export function listPlayers(query) {
  const q = query || '';
  return recordIn('library', 'ListPlayers', [q], { query: q }, () => ProfileService.ListPlayers(q));
}
// getCareerTrend is the Profile trend's series read. scope is the Profile's scope
// (window, map, side): the series keeps the matches the scope selects. Without a
// scope (the Career sparklines) it is the all-time series.
export function getCareerTrend(steamId, metric, scope = null) {
  const sc = scope ?? { window: 'all', map: 'all', side: 'all' };
  const args = [steamId, metric, sc.window, sc.map, sc.side];
  return recordIn(`player:${steamId}`, 'GetCareerTrend', args, { metric, window: sc.window, map: sc.map, side: sc.side }, () =>
    ProfileService.GetCareerTrend(...args),
  );
}
// getProfileClutches is the Profile clutch situation list (DESIGN 5.9): one row per
// clutch across the player's extracted matches, in match order, computed in Go.
export function getProfileClutches(steamId) {
  return recordIn(`player:${steamId}`, 'GetProfileClutches', [steamId], {}, () =>
    ProfileService.GetProfileClutches(steamId),
  );
}

// --- MetricsService (M5) -----------------------------------------------------

// listMetrics is the library-wide metric-definition list (Match's pinned
// columns, Reports) — refetched on every mount/tab
// switch before this; one read-cached entry now, like listMapNames.
export function listMetrics() {
  return recordIn('library', 'ListMetrics', [], {}, () => MetricsService.ListMetrics());
}
// listMetricsPage is the Builder list's keyset window ("Load more"): the
// same canonical order as listMetrics, ONE window of `limit` rows
// strictly after `afterID` (0 = the first window), narrowed SERVER-side
// by `query` (case-insensitive LIKE over name/title) AND by the five
// SERVER-side filter groups — `originFilter` (the Origin group's checked
// set: '' = every box, 'none' = no box, or the canonical comma-subset of
// builtin/user/plugin where 'user' is the Custom box and 'plugin' the
// Plugin box — store.ListMetricsPage's vocabulary),
// `formatFilter`
// (Type: '' = every format, 'none' = none, or the canonical comma-subset
// of format tokens where 'auto' names the '' format — the store's
// vocabulary, store.ListMetricsPage), returned as {rows, hasNext}. The
// sixth group (Pinning) is render-time in the view — pins live in
// localStorage and never reach this call.
// Read-cached keyed (query, originFilter, formatFilter, afterID, limit) — every filter rides the args, so they
// join the ONE existing cache key and need no second cache — like
// listMatchesPage, and the WHOLE cache (this entry included) flushes on
// every spectra:* event and inside the mutating wrappers below:
// invalidate() marks the cache stale, so one save/delete refetches both
// the paged window and listMetrics.
export function listMetricsPage(query, originFilter, formatFilter, afterID, limit) {
  return recordIn(
    'library',
    'ListMetricsPage',
    [query, originFilter, formatFilter, afterID, limit],
    { query, originFilter, formatFilter, afterID, limit },
    () => MetricsService.ListMetricsPage(query, originFilter, formatFilter, afterID, limit),
  );
}
// saveMetric/deleteMetric are mutating wrappers like deleteMatch: they
// invalidate on SUCCESS (SaveMetric/DeleteMetric emit no spectra:* event,
// so without the flush the Builder's list read — cached under the
// pre-save listMetrics/ListMetricsPage key — served the stale promise and
// a saved metric never appeared / a deleted one never left).
export function saveMetric(m) {
  return MetricsService.SaveMetric(m).then((r) => {
    invalidate();
    return r;
  });
}
export function deleteMetric(id) {
  return MetricsService.DeleteMetric(id).then((r) => {
    invalidate();
    return r;
  });
}
// setMetricEnabled turns a metric on or off (a disabled metric is stored, never computed). Enabling
// marks the metric behind in the store; nothing is computed here, so the next read works it out.
export function setMetricEnabled(id, enabled) {
  return MetricsService.SetMetricEnabled(id, enabled).then((r) => {
    invalidate();
    return r;
  });
}
// saveBuiltinMetric / restoreBuiltinMetric: the in-place edit of a builtin
// metric's SQL (owner ruling 44). They change the stored definition and its
// values, so they invalidate on success like saveMetric.
export function saveBuiltinMetric(id, expr) {
  return MetricsService.SaveBuiltinMetric(id, expr).then((r) => {
    invalidate();
    return r;
  });
}
export function restoreBuiltinMetric(id) {
  return MetricsService.RestoreBuiltinMetric(id).then((r) => {
    invalidate();
    return r;
  });
}
// previewMetric runs a compiled expression: id rides an empty expr (the
// SAVED definition, addressing read off its row),
// a non-empty expr is ad-hoc. The scope is derived from the statement's
// binds (ruling 51), so the draft carries no addressing of its own.
// DESIGN §5 PREVIEW CRITERION: this is the ON-DEMAND CALCULATOR for
// unsaved/dirty drafts (authoring state has no stored rows). A saved +
// unmodified definition must instead read its stored rows through
// getMetricValuesForMatch/getMetricValuesForPlayer below — never this.
export function previewMetric(id, expr, limit) {
  const e = expr || '';
  const n = limit || 200;
  return metricValues.readRecordIn('library', 'PreviewMetric', { id, expr: e, limit: n }, () => MetricsService.PreviewMetric(id, e, n));
}
// validateExpr is the Builder's live check: the one save gate over the
// statement alone.
export function validateExpr(expr) {
  return metricValues.readRecordIn('library', 'ValidateExpr', { expr }, () => MetricsService.ValidateExpr(expr));
}

// --- Stored metric values + compute state (design §5) ----------------------
// THE canonical reads: fresh stored rows only (the store applies the
// same behind predicate the state reads spell, so a stale row never
// leaves it), canonical metric order, DTO exactly
// {metricId, subjectKey, dim, value, valueKey} — no stamp field exists to render.
// Read-cached through the SAME cachedRead as every other read here
// (keyed (method, args), flushed by the spectra:* listeners above —
// metric-done joins them for the stored rows a read computed). metricIDs = the view's pin/checkbox set (empty = every
// metric). Match grain vs career grain: steamID "" reads the whole
// career bucket (the value slot's unit coverage + Builder's
// all-players preview), non-empty narrows to one player.
// Named metric sets go through the metric value drainer (metricvaluedrainer.js):
// reads queued in the same tick share one batch call. An empty set means every
// metric and is never batched, so it keeps its own single call.
// One drainer serves every kind of stored read and the compute states; the
// newest read's scope wins across all of them. Per-subject kinds (match, round,
// series) make one call per subject; batched kinds (player, state) make one call
// per pass for every subject or unit in it; the record kind (recordRead) makes
// one call per scope for a whole-record read (recordRead for a match, recordIn for a
// player or the library).
const metricValues = createMetricValueDrainer({
  match: (matchID, ids) => MetricsService.GetMetricValuesForMatchBatch(matchID, ids),
  round: async ({ matchID, round }, ids) => {
    const rows = (await MetricsService.GetMetricValuesForRound(matchID, round, ids)) || [];
    return ids.map((metricId) => ({ metricId, values: rows.filter((r) => r.metricId === metricId), error: '' }));
  },
  series: async (steamID, ids) => {
    const points = (await MetricsService.GetMetricSeries(steamID, ids)) || [];
    return ids.map((metricId) => ({ metricId, values: points.filter((p) => p.metricId === metricId), error: '' }));
  },
  player: (steamIDs, ids) => MetricsService.GetMetricValuesForPlayerBatch(steamIDs, ids).then((rs) => rs || []),
  state: (units) => MetricsService.GetMetricStatesBatch(units).then((us) => us || []),
});
// Teardown for the metric value drainer: rejects its queued and in-flight
// reads and makes later ones fail fast. No app-level teardown hook exists in
// the frontend yet, so nothing calls this today; call it from the app's
// shutdown path if one is added.
export function stopMetricValueReads() {
  metricValues.stop();
}
// App shutdown: the main window's close. Wails v3 dispatches
// 'common:WindowClosing' into the webview from the window's close path (the
// Go-side window event, event id 1030), so this is the frontend event that
// fires on close. Registered once per process beside the drainer.
Events.On('common:WindowClosing', () => stopMetricValueReads());
// drainerRead is cachedRead for a read the drainer serves. The owner joins the
// shared request (a cache hit counts as a waiter too), so the drainer drops the
// request only when no live owner still waits on it. A shared request the
// drainer already dropped is not returned again: a live owner reads afresh.
function drainerRead(method, args, owner, read) {
  const p = cachedRead(method, args, read);
  if (metricValues.dropped(p)) return owner.alive() ? read() : p;
  metricValues.share(p, owner);
  return p;
}
// recordRead is a whole-record match read through the drainer (kind 'record'):
// cachedRead stays the outer layer, and the drainer's one call is fetch, the
// bare service call. nonIDArgs are the args beyond the match id.
function recordRead(method, args, matchID, nonIDArgs, fetch) {
  return recordIn(`match:${matchID}`, method, args, nonIDArgs, fetch);
}
// recordIn is recordRead for any record unit: "match:<id>", "player:<steamID>" or
// "library". args is the cache key (cachedRead's outer layer); nonIDArgs is the
// drainer scope's argument part.
function recordIn(unit, method, args, nonIDArgs, fetch) {
  return drainerRead(method, args, LIVE_OWNER, () => metricValues.readRecordIn(unit, method, nonIDArgs, fetch));
}
// owner (componentruntime/owner.js) is the read's owner lifetime; it defaults
// to a live owner, so callers without a frame are unchanged.
export function getMetricValuesForMatch(matchID, metricIDs, owner = LIVE_OWNER) {
  const ids = metricIDs || [];
  if (!ids.length) {
    return drainerRead('GetMetricValuesForMatch', [matchID, ids], owner, () =>
      metricValues.readRecordIn(`match:${matchID}`, 'GetMetricValuesForMatch', { ids: [] }, () =>
        MetricsService.GetMetricValuesForMatch(matchID, []), owner));
  }
  return drainerRead('GetMetricValuesForMatch', [matchID, ids], owner, () => metricValues.read(matchID, ids, owner));
}
// getMetricValuesForRound is the ROUND-grain stored read (ruling 41): the
// fresh rows of one round of one match for the round-bound metrics.
// Absent rows are absent (no data is a dash, never a 0). A named set goes
// through the drainer (one call per round per pass); an empty set keeps its
// direct call, as for the match and player reads.
export function getMetricValuesForRound(matchID, round, metricIDs, owner = LIVE_OWNER) {
  const ids = metricIDs || [];
  const args = [matchID, round, ids];
  if (ids.length) {
    return drainerRead('GetMetricValuesForRound', args, owner, () => metricValues.readRound(matchID, round, ids, owner));
  }
  return drainerRead('GetMetricValuesForRound', args, owner, () =>
    metricValues.readRecordIn(`match:${matchID}`, 'GetMetricValuesForRound', { round, ids: [] }, () =>
      MetricsService.GetMetricValuesForRound(matchID, round, []), owner));
}
// Career ('' steam id) reads and empty-set reads keep their direct single
// call: the career bucket is not a per-player scope, and an empty set means
// every metric, so neither is batched.
export function getMetricValuesForPlayer(steamID, metricIDs, owner = LIVE_OWNER) {
  const ids = metricIDs || [];
  const args = [steamID || '', ids];
  if (steamID && ids.length) {
    return drainerRead('GetMetricValuesForPlayer', args, owner, () => metricValues.readPlayer(steamID, ids, owner));
  }
  return drainerRead('GetMetricValuesForPlayer', args, owner, () =>
    metricValues.readRecordIn(steamID ? `player:${steamID}` : 'library', 'GetMetricValuesForPlayer', { ids }, () =>
      MetricsService.GetMetricValuesForPlayer(steamID || '', ids), owner));
}
// getMetricValuesForMap is the MAP-grain stored read: the fresh map-scoped rows
// of one official map (mapName, e.g. "de_mirage"), for the named metric set
// (empty = every metric). A record read: one call per unit per pass, not
// batched. Absent rows are absent.
export function getMetricValuesForMap(mapName, metricIDs, owner = LIVE_OWNER) {
  const ids = metricIDs || [];
  return metricValues.readRecordIn(`map:${mapName || ''}`, 'GetMetricValuesForMap', { ids }, () =>
    MetricsService.GetMetricValuesForMap(mapName || '', ids), owner);
}
// getMetricSeries is the MATCH-grain SERIES read — the third canonical
// grain of the same stored-value contract: one player's fresh rows across
// many matches, for the caller's metric set (the profile history table's
// per-match halves). Same honesty as the value reads: fresh rows only, a
// match with no fresh row comes back as NO point, so the view renders the
// state — never a fallback number. steamID rides the key (a series is one
// subject), metricIDs the requested id set. A named set for one steam id goes
// through the drainer; the career bucket ('') and an empty set keep the direct call.
export function getMetricSeries(steamID, metricIDs, owner = LIVE_OWNER) {
  const ids = metricIDs || [];
  const args = [steamID || '', ids];
  if (steamID && ids.length) {
    return drainerRead('GetMetricSeries', args, owner, () => metricValues.readSeries(steamID, ids, owner));
  }
  return drainerRead('GetMetricSeries', args, owner, () =>
    metricValues.readRecordIn(steamID ? `player:${steamID}` : 'library', 'GetMetricSeries', { ids }, () =>
      MetricsService.GetMetricSeries(steamID || '', ids), owner));
}
// careerRows is THE one batched career-bucket fetch for a roster-sized
// surface: resolve each seed NAME through the catalog (a name the catalog
// does not carry drops out — its slot renders the honest state, never a
// number), then ONE steamID "" read of the whole bucket for every
// resolved id — never per-player calls. Returns name → {def, bySteam:
// steamId → row ({value, n, format})} so a caller can both render the
// value through fmtMetric and carry the definition's Formula/title.
// The underlying read is the drainer's, so concurrent widgets share one
// backend call and a spectra:* flush is picked up by the next ask. A failed
// read rejects: callers render the honest dash — never a Go-computed number,
// never a fabricated 0.
export function careerRows(names) {
  return listMetrics().then((defs) => {
    const byName = new Map((defs || []).map((d) => [d && d.name, d]));
    const wanted = names
      .map((n) => byName.get(n))
      .filter((d) => d && (d.scope || 'match') === 'profile');
    if (!wanted.length) return new Map();
    return getMetricValuesForPlayer('', wanted.map((d) => d.id)).then((values) => {
      const out = new Map(wanted.map((d) => [d.name, { def: d, bySteam: new Map() }]));
      for (const v of values || []) {
        for (const d of wanted) {
          if (v.metricId === d.id) {
            out.get(d.name).bySteam.set(v.subjectKey, { value: v.value, format: d.format });
          }
        }
      }
      return out;
    });
  });
}
// getPlayerRefs is one match's roster (identity + final side + bot
// flag) — Reports' appendix labels the stored rows with it (the value
// read carries steam ids only; names stay a roster concern). Read-
// cached like the other single-match reads.
export function getPlayerRefs(matchID) {
  return recordRead('GetPlayerRefs', [matchID], matchID, {}, () => MatchService.GetPlayerRefs(matchID));
}

// getMetricComputeState is DELIBERATELY NOT cached (design §5): the
// transient processing/failed words live in Go memory and change
// without a data event — a cache would serve them stale. Every view
// refetches it on mount; spectra:metric-done is the other moment (a read
// that computed units closes with it), and a state change is also seen on
// the view's next read.
export function getMetricComputeState() {
  return metricValues.readRecordIn('library', 'GetMetricComputeState', {}, () => MetricsService.GetMetricComputeState());
}

// getMetricStates is the uncached scoped read: each metric's state for ONE
// unit. scope is 'match' (id = match id) or 'player' (id = steam id); another
// unit being behind never marks this one. Uncached on purpose: the drainer
// coalesces the reads of one pass into one GetMetricStatesBatch call and keeps
// nothing once it has settled, so a state change is seen on the next read.
export function getMetricStates(scope, id, owner = LIVE_OWNER) {
  return metricValues.readState(scope, id, owner);
}

// listRunningMetrics / cancelMetric back the Builder's running-metrics
// popup: the saved metrics with a statement running right now (never
// cached — a run starts and ends without a data event), and the user's
// cancel of one of them. A cancelled metric keeps no values and is held
// until it is saved again (Go side: the cancel hold, metriccompute.go).
export function listRunningMetrics() {
  return metricValues.readRecordIn('library', 'ListRunningMetrics', {}, () => MetricsService.ListRunningMetrics());
}
export function cancelMetric(id) {
  return MetricsService.CancelMetric(id);
}

// --- Metric compute progress store -----------------------------------------
// spectra:metric-progress {metricId, stage, done, total} — the ONE feed
// of a metric's honest k/N while a read computes its units (progress-only,
// so it never flushes the read cache above). done and total count UNITS
// the read settled and planned for that metric (metricprogress.go); stage
// is 'compute'. Mirrors the jobProgress store: keyed by metricId, subscribed
// by every value slot so a cell flips to processing the moment a read starts
// computing its metric (and its bar quantifies from done/total).
// spectra:metric-done {metricIds} closes the read: it flushes the read cache
// (the rows it computed changed) and clears ONLY the named metrics' entries,
// so a concurrent read's bars for other metrics stay up. Listeners register
// lazily on the first subscription (services.js is a singleton; nothing
// subscribes before a view mounts).
const metricProgress = new Map(); // metricId -> {metricId, stage, done, total}
const metricProgressSubs = new Set();
let metricProgressOn = false;

function emitMetricProgress() {
  const snapshot = new Map(metricProgress);
  for (const fn of metricProgressSubs) fn(snapshot);
}

function ensureMetricProgressEvents() {
  if (metricProgressOn) return;
  metricProgressOn = true;
  Events.On('spectra:metric-progress', (ev) => {
    const d = ev && ev.data;
    if (d && d.metricId != null) {
      metricProgress.set(d.metricId, d);
      emitMetricProgress();
    }
  });
  Events.On('spectra:metric-done', (ev) => {
    const d = ev && ev.data;
    const ids = d && Array.isArray(d.metricIds) ? d.metricIds : [];
    let cleared = false;
    for (const id of ids) cleared = metricProgress.delete(id) || cleared;
    if (cleared) emitMetricProgress();
  });
}

// subscribeMetricProgress hands cb the current snapshot (Map metricId →
// payload) synchronously and on every tick; returns an unsubscribe fn
// ($effect cleanup). See lib/metricstate.js for the display helpers.
export function subscribeMetricProgress(cb) {
  ensureMetricProgressEvents();
  metricProgressSubs.add(cb);
  cb(new Map(metricProgress));
  return () => metricProgressSubs.delete(cb);
}

// onMetricDone is the completion trigger: the stored rows (and the
// compute state) changed, so a view refetches — the read cache already
// flushed through the listener set at the top of this file.
export function onMetricDone(callback) {
  return onEvent('spectra:metric-done', callback);
}

// --- QueryService (M5) -------------------------------------------------------

// runQuery is a user SQL read: the console's run (the drainer's sql kind, scope =
// the bound text, the same route as componentQuery). The history row is an
// explicit action: the fetch closure records it once per run that executes, so a
// drainer-coalesced read that shares this fetch records one row. A failed record
// never fails the run. The run itself is unbounded — no row cap, no timeout.
export function runQuery(sql) {
  return metricValues.readSQL(sql, () => runAndRecord(sql));
}
async function runAndRecord(sql) {
  const t0 = Date.now();
  let res;
  try {
    res = await QueryService.Run(sql);
  } catch (e) {
    await recordHistory(sql, Date.now() - t0, 0, false);
    throw e;
  }
  await recordHistory(sql, Date.now() - t0, res?.rowCount ?? 0, !res?.err);
  return res;
}
async function recordHistory(sql, ms, rows, ok) {
  try {
    await QueryService.RecordHistory(sql, ms, rows, ok);
  } catch {
    // Best-effort: a history write failure is dropped, as Run's always was.
  }
}
// cancelQuery stops the console run in flight (Go: the run registry in
// queryservice.go — the statement's context is cancelled, the driver
// interrupts it, and Run comes back with the canceled failure in .err,
// which the console renders like any failed run). It is a NO-OP with
// nothing running: the console shows Cancel only while a run runs.
export function cancelQuery() {
  return QueryService.CancelQuery();
}
export function getSchema() {
  return metricValues.readRecordIn('library', 'GetSchema', {}, () => QueryService.GetSchema());
}
// getMetricTables: the tables a metric statement may read (the save gate's allowlist),
// for the Builder's completions.
export function getMetricTables() {
  return metricValues.readRecordIn('library', 'MetricReadableTables', {}, () => QueryService.MetricReadableTables());
}
// componentQuery is a user component's query(sql) (lib/componentruntime/
// readapi.js): the console's read-only connection with no row cap, no
// timeout and no history entry. Deliberately NOT read-cached: a component
// read is live and carries no freshness. It goes through the drainer (kind
// 'sql') so the reads of one pass share one call per bound text; the drainer
// is coalescing only, nothing is kept once a read settles. owner is the
// caller's owner lifetime. Failures come back in .err, like runQuery's.
export function componentQuery(sql, owner = LIVE_OWNER) {
  return metricValues.readSQL(sql, () => QueryService.ComponentQuery(sql), owner);
}

// --- ComponentService (Component builder) -----------------------------------
// The user components the builder lists, saves and deletes. Not read-cached:
// the builder re-reads the list after every write. saveComponent runs the
// save gate FIRST (componentruntime/savegate.js) and refuses a source the
// gate rejects, so the write never happens for an uncompilable source.
// Go refuses what it can decide (a name, the built-in namespace, a duplicate,
// a delete or rename while placed); those rejections pass through unchanged.
export function listComponents() {
  return metricValues.readRecordIn('library', 'ListComponents', {}, () => ComponentService.ListComponents());
}
export async function saveComponent(original, name, source) {
  const gate = await gateComponentSave(source);
  if (!gate.ok) throw new Error(refusalText(gate));
  return ComponentService.SaveComponent(original || '', name || '', source, gate.refs);
}
export function deleteComponent(name) { return ComponentService.DeleteComponent(name); }

// --- ZoneService (zone set editor) ------------------------------------------
// The per-map zone sets and each map's active choice. Reads take the drainer's
// record kind (the library unit, as listComponents does) and so refresh after a
// write through invalidate(). Writes are named actions (drainer-bypass.test.js
// ACTIONS) and call invalidate() once the write lands. origin is a
// zoneOriginFilter word: "" all, "none", or a canonical subset of
// extracted,user,plugin.
export function listZoneSets(mapName, origin) {
  const m = mapName || '';
  const o = origin || '';
  return recordIn('library', 'ListZoneSets', [m, o], { mapName: m, origin: o }, () => ZoneService.ListZoneSets(m, o));
}
export function getZoneSet(id) {
  return recordIn('library', 'GetZoneSet', [id], { id }, () => ZoneService.GetZoneSet(id));
}
// kickZoneRecompute runs after a zone-set write that can move a map's effective
// set: the store deleted the affected matches' ZoneLinks stamps, so they read
// behind. The bulk recompute resolves that set server-side (a no-op when nothing
// is behind), the same one background batch a rules save kicks. Fire-and-forget:
// the zone write has already landed.
function kickZoneRecompute() {
  recomputeAll().catch((e) => console.error('recompute after a zone-set write failed', e));
}
export async function saveZoneSet(set) {
  const out = await ZoneService.SaveZoneSet(set);
  invalidate();
  kickZoneRecompute();
  return out;
}
export async function copyZoneSet(id, name) {
  const out = await ZoneService.CopyZoneSet(id, name);
  invalidate();
  return out;
}
export async function deleteZoneSet(id) {
  await ZoneService.DeleteZoneSet(id);
  invalidate();
  kickZoneRecompute();
}

// restoreZoneSet drops an extracted set's edits: the set reads its shipped zones again.
export async function restoreZoneSet(id) {
  await ZoneService.RestoreZoneSet(id);
  invalidate();
  kickZoneRecompute();
}
export async function setActiveZoneSet(mapName, id) {
  await ZoneService.SetActiveZoneSet(mapName, id);
  invalidate();
  kickZoneRecompute();
}
export async function clearActiveZoneSet(mapName) {
  await ZoneService.ClearActiveZoneSet(mapName);
  invalidate();
  kickZoneRecompute();
}
// --- Builtin edits and view placements (owner ruling 43; C5f) ----------------
// listBuiltinOverrides is the edited builtins ({id, source}); a builtin absent
// from it renders its shipped source. Not read-cached: the Builder re-reads it
// after every write, and every mounted builtin resolves through it.
export function listBuiltinOverrides() {
  return metricValues.readRecordIn('library', 'ListBuiltinOverrides', {}, () => ComponentService.ListBuiltinOverrides());
}
// saveBuiltinOverride runs the save gate FIRST, as saveComponent does, so an
// edited builtin that does not compile is refused with its line and never
// stored.
export async function saveBuiltinOverride(id, source) {
  // The built-in's own rules: its relative imports are curated helpers.
  const gate = await gateComponentSave(source, builtinSourceDir(id || ''));
  if (!gate.ok) throw new Error(refusalText(gate));
  return ComponentService.SaveBuiltinOverride(id || '', source);
}
// deleteBuiltinOverride restores one builtin to its shipped source.
export function deleteBuiltinOverride(id) { return ComponentService.DeleteBuiltinOverride(id || ''); }
// Placements: one surface's rows (match-view, profile-view). An empty list
// means the surface renders its default composition.
export function listPlacements(surface) {
  const s = surface || '';
  return metricValues.readRecordIn('library', 'ListPlacements', { surface: s }, () => ComponentService.ListPlacements(s));
}
export function setPlacements(surface, rows) { return ComponentService.SetPlacements(surface || '', rows); }
export function resetPlacements(surface) { return ComponentService.ResetPlacements(surface || ''); }
// listSavedQueriesPage is the console saved list's keyset window ("Load
// more"): `limit` rows strictly after `afterName` ("" = the first
// window) in name ASC, narrowed by the search needle `q` ("" = no
// search — a substring of the name, description or statement, matched
// server-side by store.ListSavedQueriesPage). Saved names are unique,
// so the cursor is just the last rendered row's name. Plain call, no
// read cache: save/delete refetch the first window immediately, and a
// cached window would only go stale between them.
export function listSavedQueriesPage(afterName, q, limit) {
  const n = limit || 0;
  const needle = q || '';
  return metricValues.readRecordIn('library', 'ListSavedQueriesPage', { afterName, q: needle, limit: n }, () => QueryService.ListSavedQueriesPage(afterName, needle, n));
}
// saveQuery INSERTs a new saved row; name AND description are both
// required server-side (neither is required to Run — that path takes raw
// SQL only). updateQuery rewrites the row with id (the console's Save
// while tied to a loaded saved query) — same required fields, and a name
// belonging to a different row reports the friendly uniqueness error.
export function saveQuery(name, sql, description) { return QueryService.SaveQuery(name, sql, description); }
export function updateQuery(id, name, sql, description) { return QueryService.UpdateQuery(id, name, sql, description); }
export function deleteQuery(id) { return QueryService.DeleteQuery(id); }
export function listQueryHistory(limit) {
  const n = limit || 50;
  return metricValues.readRecordIn('library', 'ListHistory', { limit: n }, () => QueryService.ListHistory(n));
}
// deleteQueryHistory removes ONE history line (the console's per-line
// Remove): history is a persisted FIFO, so the row must go server-side —
// a frontend-only splice would resurrect on the next fetch. Unknown ids
// report the service's friendly "no query history entry with id".
export function deleteQueryHistory(id) { return QueryService.DeleteHistory(id); }
export function clearQueryHistory() { return QueryService.ClearHistory(); }

// --- PlatformService (M5) ----------------------------------------------------

// getReportFields: the fields a template of the scope can reference (its data's
// names and types), for the Report builder's completions.
export function getReportFields(scope) {
  return metricValues.readRecordIn('library', 'ReportFields', { scope }, () => PlatformService.ReportFields(scope));
}
export function listPlugins() {
  return metricValues.readRecordIn('library', 'ListPlugins', {}, () => PlatformService.ListPlugins());
}
// choosePluginFile opens the native manifest-file picker — THE plugin
// source picker (install takes a single spectra-plugin.json, w27 — no
// native dialog on Linux/Windows mixes files and folders anyway).
// Resolves to "" on cancel (the chooseDemoDir pattern).
export function choosePluginFile() { return PlatformService.ChoosePluginFile(); }
// installPlugin/setPluginEnabled/removePlugin are mutating wrappers like
// saveMetric/deleteMetric: no event fires when the op itself resolves,
// so the wrapper must flush the read cache on SUCCESS — otherwise
// listMetrics/listMetricsPage serve the pre-mutation promise and a
// re-enabled plugin's metrics appear as ghosts (or new ones never show)
// until an unrelated flush. Go marks a plugin op's metric dependents
// behind in the store (platformservice.go), but nothing emits an event
// for that, so it cannot cover the definition-list change; this
// invalidate() closes that window. The flush is the FULL invalidate();
// a rejected op changes nothing and does not flush.
// A plugin's components store their source, and their references come from the save gate (which
// runs here). An enabled plugin's components record theirs now, so a metric or component they use
// cannot be deleted or renamed out from under them. A component whose source fails the gate records
// none, and shows its own error where it is used.
async function recordPluginRefs(st) {
  const id = st && st.manifest && st.manifest.id;
  const comps = (st && st.manifest && st.manifest.components) || [];
  if (!id || !st.enabled || comps.length === 0) return;
  const rows = [];
  for (const c of comps) {
    const gate = await gateComponentSave(c.source).catch(() => null);
    if (gate && gate.ok) {
      rows.push({
        name: c.name,
        components: (gate.refs && gate.refs.components) || [],
        metrics: (gate.refs && gate.refs.metrics) || [],
      });
    }
  }
  await ComponentService.RecordPluginComponentRefs(id, rows);
}
export function installPlugin(path) {
  return PlatformService.InstallPlugin(path).then(async (r) => {
    try {
      await recordPluginRefs(r);
    } finally {
      invalidate();
    }
    return r;
  });
}
export function setPluginEnabled(id, enabled) {
  return PlatformService.SetPluginEnabled(id, enabled).then(async (r) => {
    try {
      if (enabled) await recordPluginRefs(r);
    } finally {
      invalidate();
    }
    return r;
  });
}
export function removePlugin(id) {
  return PlatformService.RemovePlugin(id).then((r) => {
    invalidate();
    return r;
  });
}
// Uncached (see the saveReportTemplate note below): a drainer read of the library unit.
export function listReportTemplates() {
  return metricValues.readRecordIn('library', 'ListReportTemplates', {}, () => PlatformService.ListReportTemplates());
}
export function renderReport(templateId, matchId, steamId, mapName) {
  const m = matchId || 0;
  const s = steamId || '';
  const mp = mapName || '';
  return metricValues.readRecordIn(m ? 'match:' + m : 'library', 'RenderReport', { templateId, matchId: m, steamId: s, mapName: mp }, () =>
    PlatformService.RenderReport(templateId, m, s, mp),
  );
}

// --- Report template mutators (the Reports builder) --------------------------
// saveReportTemplate writes ONE user template: an empty id CREATES (the
// Go side mints the slug from the title and de-dupes it), a non-empty id
// replaces that stored row — so a fork of a built-in/plugin source sends
// an empty id, exactly like the metric editor's `id: 0` payload.
// deleteReportTemplate removes a stored row (user templates only — a
// built-in or plugin id has no row and reports the service's error).
// Both are plain calls: listReportTemplates above is NOT read-cached, so
// there is nothing to invalidate here.
export function saveReportTemplate(t) { return PlatformService.SaveReportTemplate(t); }
export function deleteReportTemplate(id) { return PlatformService.DeleteReportTemplate(id); }
// saveBuiltinReport / restoreBuiltinReport: the in-place edit of a builtin
// report's text (owner ruling 44). Only the body is edited; the list is
// re-read by the caller.
export function saveBuiltinReport(id, body) { return PlatformService.SaveBuiltinReport(id, body); }
export function restoreBuiltinReport(id) { return PlatformService.RestoreBuiltinReport(id); }
// renderReportDraft renders a DRAFT body (unsaved edits) through the
// SAME Go render path renderReport takes — the builder's Preview. It
// stores nothing; scope/body are re-validated server-side.
export function renderReportDraft(scope, body, matchId, steamId, mapName) {
  const m = matchId || 0;
  const s = steamId || '';
  const mp = mapName || '';
  const b = body || '';
  return metricValues.readRecordIn(m ? 'match:' + m : 'library', 'RenderReportDraft', { scope, body: b, matchId: m, steamId: s, mapName: mp }, () =>
    PlatformService.RenderReportDraft(scope, b, m, s, mp),
  );
}

// --- Build plugin (the Settings "Build plugin…" dialog) ----------------------
// buildPluginBundle composes + validates the single-file plugin manifest
// SERVER-side from the picked ids (stored user-origin metrics and user
// report templates only — the frontend never decides what goes in) and
// returns the exact JSON text to hand to saveText. It reads the stored metrics and
// templates, so it goes through the drainer's uncached library read (nothing is
// kept once it settles): a build always sees the current rows.
export function buildPluginBundle(name, version, metricIDs, templateIDs, componentNames, zoneSetNames) {
  const args = { name, version, metricIDs: metricIDs || [], templateIDs: templateIDs || [], componentNames: componentNames || [], zoneSetNames: zoneSetNames || [] };
  return metricValues.readRecordIn('library', 'BuildPluginBundle', args, () =>
    PlatformService.BuildPluginBundle(name, version, args.metricIDs, args.templateIDs, args.componentNames, args.zoneSetNames),
  );
}

// The user's own zone sets the Build-plugin dialog offers (summaries; the zones are inlined
// server-side by buildPluginBundle). Read like listComponents: the dialog re-reads on every open.
export function listUserZoneSets() {
  return metricValues.readRecordIn('library', 'ListZoneSets', {}, () => ZoneService.ListZoneSets('', 'user'));
}

// --- MapPackService -----------------------------------------------------------
// Radar extraction from the user's local CS2 install (Valve IP stays
// local — see internal/mappack). Packs load through loadMapPack().

// lowMemoryWarning asks the backend whether a user-started read should ask
// first (maps among its work and free memory short, by the budget's own rule).
export function lowMemoryWarning(cs2Dir) {
  return MapPackService.LowMemoryWarning(cs2Dir || '');
}
// getTileDetail / setTileDetail: the resolution of the next high-res render (fhd, the default; qhd,
// uhd4k). Setting it starts no work and changes no map.
export function getTileDetail() {
  return metricValues.readRecordIn('library', 'TileDetail', {}, () => MapPackService.TileDetail());
}
export function setTileDetail(key) {
  return MapPackService.SetTileDetail(key);
}
// tileDetailNote names the high-res render a map's tiles are drawn in when the export resolution is finer
// than it ('' when the export is not finer, the map shows its game radar, or it has no tiles). A read keyed by its arguments.
export function tileDetailNote(mapName, resolution) {
  const args = { mapName: mapName || '', resolution: resolution || '' };
  return metricValues.readRecordIn('library', 'TileDetailNote', args, () =>
    MapPackService.TileDetailNote(args.mapName, args.resolution),
  );
}
// extractedMaps lists every map the app has extracted: {name, render} where render is the high-res
// render's resolution ('fhd' | 'qhd' | 'uhd4k') or '' when the map has none.
export function extractedMaps() {
  return metricValues.readRecordIn('library', 'ExtractedMaps', {}, () => MapPackService.ExtractedMaps());
}
// renderMaps renders the named maps in high-res (one call for the whole batch from the render queue). Its
// answer is {error, run}: error is the refusal or failure text ('' on success), run the final snapshot of the run.
export function renderMaps(cs2Dir, names) {
  return runWork('assets', MapPackService.RenderMaps(cs2Dir || '', names || []));
}
// cancelRenderMap takes a map of the render run out of it while it waits to draw: true when the backend took it out.
export function cancelRenderMap(name) {
  return MapPackService.CancelRenderMap(name);
}
// highResRadar / setHighResRadar: the Appearance setting. On (the default) shows a map's high-res render
// where one exists; Off shows the game's own radar everywhere. Renders are kept either way.
export function highResRadar() {
  return metricValues.readRecordIn('library', 'HighResRadar', {}, () => MapPackService.HighResRadar());
}
export function setHighResRadar(on) {
  return MapPackService.SetHighResRadar(!!on);
}
// getCrashNotice / dismissCrashNotice: the start-up notice of a session that
// ended during heavy work (heavymarker.go). Read by crashnotice.svelte.js.
export function getCrashNotice() {
  return AppService.CrashNotice();
}
export function dismissCrashNotice() {
  return AppService.DismissCrashNotice();
}
export function getMapPackStatus() {
  return metricValues.readRecordIn('library', 'GetMapPackStatus', {}, () => MapPackService.GetMapPackStatus());
}
// setCS2Dir validates + persists a manually chosen CS2 folder — the
// second half of chooseCS2Dir, used by both "Choose folder…" buttons.
export function setCS2Dir(path) {
  return MapPackService.SetCS2Dir(path || '');
}
export function chooseCS2Dir() { return MapPackService.ChooseCS2Dir(); }

// getMapChoices probes the CS2 install ('' = the saved one) for the map list:
// the active-duty pool, every offered map, and what the next read selects. A
// read, so it takes the drainer's library unit like the other status reads.
export function getMapChoices(cs2Dir) {
  return metricValues.readRecordIn('library', 'GetMapChoices', { cs2Dir: cs2Dir || '' }, () =>
    MapPackService.GetMapChoices(cs2Dir || ''),
  );
}
// setMapsSelected turns the named maps on or off for the next read. It saves
// the choice only (no data changes); the cached map probe is dropped after.
export function setMapsSelected(cs2Dir, names, selected) {
  return MapPackService.SetMapsSelected(cs2Dir || '', names, !!selected).then((r) => {
    invalidate();
    return r;
  });
}

// THE "extracted CS2 data changed" signal. Fired by extractAll's wrapper
// once the icon/sound memos and the read cache are reset, so a listener
// that re-reads gets fresh data. It fires when a run ENDS, success or
// failure: the run is atomic on the Go side, but a failed run can still
// have promoted data (a partial promote), so a failure must refresh too.
// Views that hold a once-loaded CS2-derived value subscribe here and
// re-read on each call (Settings: analysis config + equipment catalog;
// Library and the builtin panels: the icon manifest via
// iconmanifest.svelte.js). Unsubscribe in onDestroy / $effect cleanup.
// Listeners run in-app only (no Wails event): the backend's
// spectra:asset-progress fires too early to re-read.
const assetsChangedListeners = new Set();

export function onAssetsChanged(callback) {
  assetsChangedListeners.add(callback);
  return () => {
    assetsChangedListeners.delete(callback);
  };
}

function notifyAssetsChanged() {
  for (const cb of [...assetsChangedListeners]) {
    try {
      cb();
    } catch (e) {
      console.error('onAssetsChanged listener failed', e);
    }
  }
}

// extractAll is THE in-app CS2 extraction: one call into
// MapPackService.ExtractAll, which runs the same runCS2Extraction the CLI
// runs (map packs + render geometry, icons, sounds, weapons). Resolves with
// the step report {cs2Dir, steps: [{name, count, items, errors}],
// rulesChanged, geometryChanged}. The icon and sound memos and the read
// cache reset when the run ends (success or failure), then onAssetsChanged
// listeners fire.
// rulesChanged means the run MOVED the analysis rule version (a changed
// equipment-price set): analyzed matches now read behind the new rules, so
// exactly one background recompute is kicked AFTER the run ends and the
// caches above have flushed. geometryChanged means the run REWROTE at least
// one map's render and door geometry: the published map geometry hash moved
// with it, so that map's matches read behind too and the SAME kick runs for
// them. A weapons-only or icons/sounds-only change sets no flag — icons and
// sounds reach no match's analysis, and a weapons change marks metrics behind
// while its carried fingerprints move the AimFacts fingerprint (the weapon
// speeds), so matches may read behind with no kick; an icons/sounds-only run
// sends no match behind.
export function extractAll(cs2Dir) {
  return runWork(
    'assets',
    MapPackService.ExtractAll(cs2Dir || '').then(
      (r) => {
        cs2DataRunEnded();
        cs2DataRunSettled(r);
        return r;
      },
      (e) => {
        cs2DataRunEnded();
        throw e;
      },
    ),
  );
}

// The tail of every CS2 data run (a read, an import), the one place it lives: the icon and sound
// memos and the read cache reset, then onAssetsChanged listeners fire (the tile caches drop there).
function cs2DataRunEnded() {
  resetIconManifest();
  resetSoundManifest();
  // Extraction rewrites the equipment prices GetEquipmentCatalog
  // reads (they come off the extracted game files), so the read
  // cache flushes with the manifests above.
  invalidate();
  notifyAssetsChanged();
}

// cs2DataRunSettled kicks the one background recompute a run earns: rulesChanged (the analysis
// rule version moved) or geometryChanged (a map's render or door geometry was rewritten) puts
// analyzed matches behind. Called after cs2DataRunEnded, so the caches have flushed. The
// submission is cheap and its errors are not the run's, so a rejection is logged, never surfaced.
// There is NO in-session recovery for that rejection: the matches stay behind until the next
// launch's startup reconciliation.
function cs2DataRunSettled(r) {
  if (r && (r.rulesChanged || r.geometryChanged)) {
    recomputeAll().catch((e) => console.error('recompute after the CS2 data run failed', e));
  }
}

// exportCS2Data writes the extracted CS2 data to dest (the path the save dialog gave) as one zip.
// Resolves {path, maps, files, bytes, error, run}; a refusal or failure has error set and changed
// nothing. A run like a read: the same family row, and refused while a read, render or video export runs.
export function exportCS2Data(dest) {
  return runWork('assets', MapPackService.ExportCS2Data(dest || ''));
}

// importCS2Data reads the archive at src (the path the file picker gave) into the data folder. Resolves
// {maps, files, changed, error, run}. An import that got past its start (changed) runs the read's tail:
// the same memo and cache resets, listeners and recompute kick, even when error is set: a failed
// database step after the promote has already moved files. A refused archive or one that failed before
// the commit changed nothing and has changed false.
export function importCS2Data(src) {
  return runWork(
    'assets',
    MapPackService.ImportCS2Data(src || '').then((r) => {
      if (r?.changed) {
        cs2DataRunEnded();
        cs2DataRunSettled(r);
      }
      return r;
    }),
  );
}
// cs2DataDefaultName is the export dialog's starting file name (spectra-cs2-data-<date>.zip).
export function cs2DataDefaultName() {
  return MapPackService.CS2DataDefaultName();
}
// chooseCS2DataFile opens the picker for an archive to import; "" means cancel.
export function chooseCS2DataFile() {
  return MapPackService.ChooseCS2DataFile();
}

// --- IconService ---------------------------------------------------------------
// Equipment-icon extraction from the same local CS2 install (weapons,
// utility, armor, bomb → SVG silhouettes in the app data dir, served at
// /api/icons/…). Lookups go through lib/replay/icons.js (loadIconManifest
// + iconURL); the manifest routes those reads, so a successful extraction
// resets the frontend's session memo — like the mutating wrappers above,
// invalidating inside the wrapper closes the refetch race.
// NOTE: bindings must be regenerated for IconService to exist (build step).

export function getIconManifest() {
  return metricValues.readRecordIn('library', 'GetIconManifest', {}, () => IconService.GetIconManifest());
}

// --- SoundService ------------------------------------------------------------
// Weapon/utility sound extraction from the same local CS2 install (fire +
// detonation samples → .wav/.mp3 in the app data dir, served at
// /api/sounds/…). Lookups go through lib/replay/sfx.js
// (loadSoundManifest); a successful extraction resets the frontend's
// session memo inside the wrapper — like the mutating wrappers above,
// invalidating inside the wrapper closes the refetch race.
// NOTE: bindings must be regenerated for SoundService to exist (build step).

export function getSoundManifest() {
  return metricValues.readRecordIn('library', 'GetSoundManifest', {}, () => SoundService.GetSoundManifest());
}

// --- DialogService (native file dialogs) --------------------------------------
// The webview can't open OS dialogs or write files; save.js wraps these into
// the saveText/saveBlob/saveExportURL helpers every download path uses.

// SaveFile opens the native save dialog; resolves to the absolute path or
// "" when the user cancels.
export function saveFile(defaultName, extensions) {
  return DialogService.SaveFile(defaultName, extensions);
}

// writeFile lands bytes on path (0o644). data rides as a standard base64
// string (encoding/json decodes it into []byte).
export function writeFile(path, data) {
  return DialogService.WriteFile(path, data);
}

// saveExport picks a path via the native dialog, then has Go fetch urlPath
// (path + query, e.g. "/api/export/library.db") through the app's own HTTP
// routes and stream it to the file — for URL-served payloads too large to
// round-trip the bindings (Replay's full-match WAVs; the /api/export
// routes also cover the library DB and rendered reports). Resolves to ""
// on cancel.
export function saveExport(urlPath, defaultName, extensions) {
  return DialogService.SaveExport(urlPath, defaultName, extensions);
}

// --- ExportService (video export session control) -----------------------------
// The WebM/MP4 bytes never cross the bindings: exportTransport.js POSTs each
// chunk to the app's HTTP route. These three are the session control calls.

export function startExport(dest, jobId) {
  return ExportService.StartExport(dest, jobId);
}

export function finishExport(id, dest) {
  return ExportService.FinishExport(id, dest);
}

export function cancelExport(id) {
  return ExportService.CancelExport(id);
}

// exportWindowIO — the two-window export's bridge (lib/replay/exportwindow.js):
// open and close the export window, and the events between the two windows.
// Events reach every window; emit resolves once the backend accepted it.
export const exportWindowIO = {
  open: (hash, jobId) => ExportService.OpenExportWindow(hash, jobId),
  close: (jobId) => ExportService.CloseExportWindow(jobId),
  emit: (name, data) => Events.Emit(name, data),
  on: (name, callback) => Events.On(name, (ev) => callback(ev && ev.data)),
  // The close trap (main.go, exportwindow.go): arm the main window's trap while an
  // export runs, and let the main window close once the user has confirmed.
  setMainCloseGuard: (jobId, on) => ExportService.SetMainCloseGuard(jobId, on),
  confirmMainClose: () => ExportService.ConfirmMainClose(),
  // The job state through the Go relay (exportrelay.go). Calls, not events: the
  // events above can be missed by the other window.
  publish: (snap) => ExportService.PublishExportJob(snap),
  read: (jobId) => ExportService.ExportJob(jobId),
  requestCancel: (jobId) => ExportService.RequestExportJobCancel(jobId),
  cancelRequested: (jobId) => ExportService.ExportJobCancelRequested(jobId),
};

// --- KVStore prefs --------------------------------------------------------------
// Durable preference storage (AutoSave — every write is on disk immediately;
// prefs.go holds the Go-side key constants). localStorage is only the
// pre-paint cache for font_size (see fontsize.js).

export function getPref(key) {
  return metricValues.readRecordIn('library', 'GetPref', { key }, () => KVStoreService.Get(key));
}
export function setPref(key, value) { return KVStoreService.Set(key, value); }

// The spatial-audio mode changed (Settings > Audio & voice). Settings calls
// notifySpatialPrefChanged(mode) after its setPref resolves; every running replay
// (match and utility) subscribes and applies the new mode to its sound engine
// without a remount. The mode is the value just written, so a listener needs no
// re-read. In-app only (same window), like onAssetsChanged. Unsubscribe on teardown.
const spatialPrefListeners = new Set();

export function onSpatialPrefChanged(callback) {
  spatialPrefListeners.add(callback);
  return () => {
    spatialPrefListeners.delete(callback);
  };
}

export function notifySpatialPrefChanged(mode) {
  for (const cb of [...spatialPrefListeners]) {
    try {
      cb(mode);
    } catch (e) {
      console.error('onSpatialPrefChanged listener failed', e);
    }
  }
}
// deletePref removes a pref so every read falls back to the default — a
// default choice is stored as its ABSENCE (UI scale medium, e.g.).
export function deletePref(key) { return KVStoreService.Delete(key); }

// --- Notes (the replay's annotation records; lib/annotations/api.js) ----------
// The record calls go through here like every backend call. Refusals reach the caller as the
// binding's error text (lib/annotations/records.js reads the code).
export function getMatchAnnotations(matchId) { return AnnotationService.GetMatchAnnotations(matchId); }
export function saveAnnotationRecord(matchId, recordId, tick, commentary, marksJSON, images, audio) {
  return AnnotationService.SaveAnnotationRecord(matchId, recordId, tick, commentary, marksJSON, images, audio);
}
export function deleteAnnotationRecord(matchId, recordId) { return AnnotationService.DeleteAnnotationRecord(matchId, recordId); }
export function deleteAnnotationDocument(matchId) { return AnnotationService.DeleteAnnotationDocument(matchId); }
export function deleteOtherAnnotationDocument(matchId, annotatorUuid) { return AnnotationService.DeleteOtherAnnotationDocument(matchId, annotatorUuid); }
export function exportAnnotationBundle(matchId, path) { return AnnotationService.ExportBundle(matchId, path); }
// The bundle import: the file picker, then a preview (stage and validate, no write), then the commit or
// the cancel.
export function chooseNotesFile() { return DialogService.OpenBundle(); }
export function previewAnnotationBundle(matchId, path) { return AnnotationService.PreviewBundleImport(matchId, path); }
export function commitAnnotationBundle(matchId) { return AnnotationService.CommitBundleImport(matchId); }
export function cancelAnnotationBundle() { return AnnotationService.CancelBundleImport(); }
export function getAnnotatorIdentity() { return AppService.GetAnnotatorIdentity(); }

// --- Voice notes and the input device (lib/annotations/voice.js; Settings → Audio & voice) ---
export function getAudioInput() { return VoiceNoteService.GetAudioInput(); }
export function setAudioInputDevice(device) { return VoiceNoteService.SetAudioInputDevice(device); }
export function startVoiceNote() { return VoiceNoteService.StartVoiceNote(); }
export function stopVoiceNote() { return VoiceNoteService.StopVoiceNote(); }
export function startTestRecording() { return VoiceNoteService.StartTestRecording(); }
export function stopTestRecording() { return VoiceNoteService.StopTestRecording(); }
export function getRecordingStatus() { return VoiceNoteService.Status(); }
export function discardRecording() { return VoiceNoteService.DiscardRecording(); }
export function setAnnotatorNickname(name) { return AppService.SetAnnotatorNickname(name); }
