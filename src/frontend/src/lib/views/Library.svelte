<script>
  import DataTable from '../components/DataTable.svelte';
  import { nextSort } from '../sortstate.js';
  import { createLoadState } from '../loadstate.svelte.js';
  import LoadBox from '../components/LoadBox.svelte';
  import {
    importDialog,
    getContentNotices,
    importPaths,
    listMatchesPage,
    listMapNames,
    listPlayers,
    listJobs,
    deleteMatch,
    matchNotesOnDelete,
    loadUtilityPins,
    evictDemoCopy,
    reprocess,
    cancelJob,
    getPref,
    setPref,
    subscribeJobProgress,
    onJobDone,
    onLibraryChanged,
    onFilesDropped,
    onAssetRun,
    onEvent,
    getMatch,
    getRounds,
    getMatchSummary,
    getVoicePresence,
    listDemoFiles,
    deleteDemoFile,
    invalidate,
    errText,
  } from '../services.js';
  import * as S from '../strings/index.js';
  import { fmtBytes, fmtDuration, fmtDate, basename, neverExtracted } from '../fmt.js';
  import { listedPlayers } from '../players.js';
  import { teamNames, teamClass } from '../teams.js';
  import { mapIconURL } from '../replay/icons.js';
  import { liveIconManifest } from '../iconmanifest.svelte.js';
  import { seed, remember } from '../viewstate.svelte.js';
  import { createImportNotice } from '../importnotice.js';
  import StatusChip from '../components/StatusChip.svelte';
  import { deriveLibraryRows, nextHeld, inFlightIds } from '../libraryrows.js';
  import { liveJobView, retainFinished, settleFinished } from '../jobview.js';
  import {
    PROBLEMS_PREF,
    problemEntries,
    parseDismissed,
    unseenProblems,
    dismissMark,
  } from '../importproblems.js';
  import SortTh from '../components/SortTh.svelte';
  import ConfirmDialog from '../components/ConfirmDialog.svelte';
  import SuggestInput from '../components/SuggestInput.svelte';
  import { utilKindLabel } from '../heatkinds.js';
  import { refreshUtilPins } from '../utilitypins.svelte.js';
  import HelpButton from '../components/HelpButton.svelte';

  // query is the route query: #/library?map=<MapName>&player=<steamid>
  // presets the structured filters below (the profile → library deep
  // link — App passes route.query through).
  let { nav = () => {}, query: routeQuery = {}, openDocs = () => {} } = $props();

  // Sortable column headers: clicking a header sorts the list by that
  // column (the store whitelists the keys — see matchListSort), a second
  // click on the active header flips the direction. The first click
  // applies the column's natural default — newest/largest first for dates
  // and sizes, A→Z for names. The split score columns default along their
  // own axis: W Score desc = most decisive finishes first, L Score asc =
  // most lopsided games first (a low loser score is a stomp either way).
  // Matchup is synthesized client-side and Actions is not data, so those
  // headers stay plain.
  const SORT_DEFAULT_DESC = {
    extracted_at: true,
    map: false,
    size: true,
    winner_score: true,
    loser_score: false,
    duration: true,
    rounds: true,
    status: false,
  };

  // Window size for the match list: one page per fetch, one more page per
  // Load-more click (backend default store.ListMatchesPageSize is the
  // same 200 — the button's row counts and the store's window agree).
  const PAGE_SIZE = 200;

  let matches = $state([]);
  // Keyset pagination ("Load more"): one window per fetch (PAGE_SIZE), and
  // hasNext is the backend's limit+1 probe — the button below the table
  // appends the NEXT window (cursor = last row's id) until it comes back
  // false. The whole window is ONE IPC call (its roster fallback rides
  // along — see applyRosters), so a list load never fans out per row.
  let hasNext = $state(false);
  let loadingMore = $state(false);
  let jobs = $state([]);
  // The table's ONE row list (libraryrows.js): libRows renders; rowState (links, pins) and the held
  // map are working memory across recomputes, written only by applyRows / applyJobs / setMatches.
  let libRows = $state([]);
  let rowState = { links: new Map(), pins: [], aliases: new Map() };
  // The Import clicks not yet settled (see doImportPaths): drawn as starting rows at once, bound
  // to their job by the enqueue reply or by path, dropped when the call settles without a job.
  let starting = $state([]);
  let callSeq = 0;
  let startSeq = 0;
  let held = new Map(); // jobId -> { job, seen }: a finished import whose match the page lacks yet
  let inFlightPrev = new Set();
  let jobsApplied = 0; // sequence of jobs replies; a page request records it to order itself against them
  let jobProgress = $state(new Map()); // jobId -> latest progress payload
  // A job's last live point after spectra:job-done drops it from jobProgress: the jobs list
  // still shows the job in flight until the post-done read lands (jobview.js). Plain mirrors
  // (livePts, finishedPts) are read by the subscription, which runs inside the mount effect.
  let livePts = new Map();
  // True while a CS2 data read runs (the Go run state, onAssetRun): drops are ignored.
  let cs2ReadActive = false;
  let finishedPts = new Map();
  let finishedLive = $state(new Map());
  // First-paint gates for the empty state — the loading ladder's rung 3
  // (the bare fallback: a centered spinner with its details text
  // underneath, TRANSIENT by the State-placement rule: never seeded,
  // never remembered, never in the URL). Until BOTH first reads have
  // answered, an empty table would claim "No matches yet" while the library
  // simply has not arrived, so the dropzone shows "Loading…" until then.
  // Cleared once and never re-armed: a later refresh keeps the rows already
  // on screen instead of flashing back to a spinner.
  // The list and the jobs load together: the first load and a sort or facet change are busy (the table is
  // held and dimmed under a spinner); a refresh of the same list is not, so the rows stay put.
  const load = createLoadState();
  const libKey = (sk = sortKey, d = desc, mf = mapFilter, pf = playerFilter) => [sk, d, mf, pf].join('|');
  // Structured list facets (ANDed with each other — store.MatchListFilter,
  // forwarded by services.js listMatches): a map substring and "has player
  // X" (exact 17-digit SteamID or name substring — one input covers both).
  // These two inputs are the Library's ONLY search: the free-text box is
  // gone (listMatches' query parameter stays in the binding/API, and every
  // fetch below simply passes ''). Seeded from the route query so a deep
  // link (#/library?map=&player=) lands pre-filtered; the preset effect
  // below re-applies them if the route query changes while this view stays
  // mounted.
  // svelte-ignore state_referenced_locally (intentional seed — the preset
  // effect below re-applies later query changes)
  let mapFilter = $state(String(routeQuery.map || ''));
  // svelte-ignore state_referenced_locally (intentional seed — ditto)
  let playerFilter = $state(String(routeQuery.player || ''));
  // Suggestion sources for the two facets, fetched once on mount: the
  // distinct maps in the library (store.ListMapNames) and every player in
  // it (listPlayers — the same library-wide career list the Profiles view
  // and the profile finder use). Both reads are invalidated with the rest
  // of the read cache on spectra:library-changed.
  let mapNames = $state([]);
  let libPlayers = $state([]);
  // Sort (key + direction) is view-local state: it restores across
  // navigation through the process-scoped registry (viewstate.svelte.js
  // — flat key, the Library is match-agnostic). The facets above stay
  // URL-owned (route query) and are deliberately NOT registered: the
  // registry never holds anything the route carries (URL wins).
  const LIB_KEY = 'library';
  const libSort = seed(LIB_KEY, { sortKey: 'extracted_at', desc: true });
  let sortKey = $state(libSort.sortKey);
  let desc = $state(libSort.desc);
  $effect(() => remember(LIB_KEY, { sortKey, desc }));
  let error = $state('');
  let importError = $state('');

  // The icons manifest, live (iconmanifest.svelte.js): its `maps` half is
  // what lets the Map column show a map's own logo. It re-reads after each
  // CS2 extraction, so a first-run extraction shows the logos without a
  // restart. A missing/failed manifest resolves to the empty one and
  // mapIconURL misses → the cell stays the bare map name, which is the
  // whole fallback contract.
  const iconHolder = liveIconManifest();
  const iconManifest = $derived(iconHolder.value);

  // Demos sitting in the configured import dirs (Settings → "Import
  // dirs") that are not in the library yet — each with a one-click
  // Import that runs through the same pipeline as drag-and-drop, plus a
  // confirmed delete-from-disk for the file itself. A file a live import
  // job claims (claimedImportPaths) is NOT listed here at all: it shows
  // only as its job in the table above — the synthetic row while it has
  // no match row, its match row after (demoRows below) — never on both
  // tables (owner, 2026-11-17).
  //
  // The table refreshes MANUALLY (owner ruling 2026-11-18): the scan
  // runs on exactly three triggers — mount, the Refresh button and match
  // deletion (onDelete) — never on job/parse transitions. A rescan
  // mid-parse only flashes the panel (the Scanning spinner swap and the
  // imported row returning for the trailing-debounce window once the
  // claim releases), and a manual refresh would not pick up a mid-parse
  // demo anyway. Job outcomes settle the rows LOCALLY instead — see
  // settleImportDirRow and doImportFile's splice.
  let demoFiles = $state([]);
  let demoScanning = $state(true); // UI: refresh button + "Scanning…" (the mount scan starts at once)
  // The scan's progress point (spectra:scan-progress → StatusChip): 0 while
  // the walk/stat phase runs (no honest denominator → the indeterminate
  // spinner), a real bytes fraction while it hashes. Transient like every
  // loading flag — never seeded, never in the URL.
  let scanProgress = $state(0);
  // Non-reactive in-flight guard: refreshDemoFiles WRITES $state
  // (demoScanning / scanProgress), so a $effect must never READ those —
  // that is why the mount $effect below SCHEDULES the first scan instead
  // of running it inline. demoScanAgain queues one follow-up scan when an
  // event lands mid-scan.
  let demoScanInFlight = false;
  let demoScanAgain = false;
  // Rows an Import click spliced OUT of the table (doImportFile), kept
  // so a job-done FAILURE can put the row back without a rescan — keyed
  // by the exact path the job carries, consumed (removed) by that job's
  // terminal event: success drops the entry (the file is imported),
  // failure/cancel re-inserts the row at its old index. Plain working
  // state like the in-flight guard above — never render state.
  const splicedImportRows = new Map(); // path -> { file, at }
  let demoError = $state('');
  let notice = $state('');
  // The import-finish content line: how many of the recently finished matches
  // have content Spectra doesn't know (importnotice.js gathers and reads them).
  let importNoticeCount = $state(0);
  const importNotice = createImportNotice({
    fetchNotices: (id) => getContentNotices(id),
    report: (n) => (importNoticeCount = n),
  });
  // The one confirmation modal (ConfirmDialog.svelte) — see onDelete /
  // onDeleteFile / onFreeCopy for the three prompts this view opens.
  let confirmDlg = $state(null);

  // Route-query presets (#/library?map=&player=): (re)apply the deep-link
  // facets when the query changes while this view stays mounted (a fresh
  // mount is already seeded by the $state initializers above). Depends on
  // the STRING values only — App hands over a fresh {query} object for
  // every query-less hash, and that identity churn must not clobber
  // filters the user typed. Writing an unchanged value is a no-op
  // (primitive equality), so the mount-time run disturbs nothing.
  $effect(() => {
    mapFilter = String(routeQuery.map || '');
    playerFilter = String(routeQuery.player || '');
  });

  // Debounced list fetch: re-arms on every sort/filter change and fires
  // 250 ms later, so typing doesn't hammer the store. First run is
  // immediate so the library loads without the debounce delay (the filter
  // state is seeded from the route query at init, so that first fetch
  // already carries any deep-link preset). The free-text query is always
  // '' — the facets are the search now.
  let firstList = true;
  $effect(() => {
    const sk = sortKey;
    const d = desc;
    const mf = mapFilter;
    const pf = playerFilter;
    if (firstList) {
      firstList = false;
      refreshList(sk, d, mf, pf, true);
      return;
    }
    const timer = setTimeout(() => refreshList(sk, d, mf, pf, true), 250);
    return () => clearTimeout(timer);
  });

  // listGen distinguishes the current window sequence from stale replies
  // (see refreshList/loadMore); non-reactive on purpose — it is not state.
  let listGen = 0;

  async function refreshList(sk = sortKey, d = desc, mf = mapFilter, pf = playerFilter, resetPins = false) {
    // Any full (re)fetch restarts the window: cursor 0, replace — a sort/
    // filter change or a spectra:* refresh must never APPEND onto the
    // previous window's rows. listGen tags the fetch so a Load-more reply
    // that lands after a restart is dropped instead of appended.
    // resetPins: a sort or filter change releases the pinned in-flight rows into the new order.
    const gen = ++listGen;
    const issued = jobsApplied;
    try {
      await load.track(listMatchesPage('', sk, d, 0, PAGE_SIZE, { map: mf, player: pf }), libKey(sk, d, mf, pf), (page) => {
        if (gen !== listGen) return;
        setMatches((page && page.rows) || [], issued, resetPins);
        hasNext = !!(page && page.hasNext);
        applyRosters(page && page.rosters);
        error = '';
      });
    } catch (e) {
      if (gen === listGen) {
        error = errText(e);
      }
    } finally {
      // The first page of the mount read (and every later window) has settled: the table stops drawing skeleton rows.
      if (gen === listGen) listReady = true;
    }
  }

  // loadMore appends the NEXT window: the cursor is the last rendered
  // row's id (the store resolves it to its stored sort value — ties are
  // broken server-side, so windows never skip or duplicate a row).
  // Duplicate ids are filtered out anyway (a row re-sorted or re-imported
  // between windows), because a repeated keyed {#each} id would throw.
  async function loadMore() {
    if (loadingMore || !hasNext || !matches.length) return;
    loadingMore = true;
    const gen = listGen;
    try {
      const last = matches[matches.length - 1];
      const page = await listMatchesPage('', sortKey, desc, last.id, PAGE_SIZE, {
        map: mapFilter,
        player: playerFilter,
      });
      if (gen !== listGen) return; // a refresh replaced the list meanwhile
      const seen = new Set(matches.map((m) => m.id));
      const add = ((page && page.rows) || []).filter((m) => !seen.has(m.id));
      setMatches([...matches, ...add], jobsApplied, true);
      hasNext = !!(page && page.hasNext);
      applyRosters(page && page.rosters);
      error = '';
    } catch (e) {
      error = errText(e);
    } finally {
      loadingMore = false;
    }
  }

  // Both facets off (also the Clear-filters button's reset).
  function clearFilters() {
    mapFilter = '';
    playerFilter = '';
  }

  function toggleSort(key) {
    const next = nextSort({ key: sortKey, desc }, key, SORT_DEFAULT_DESC);
    sortKey = next.key;
    desc = next.desc;
  }

  // jobsGen distinguishes the current jobs snapshot from stale replies
  // (the refreshList/loadMore listGen pattern): two refreshes in flight
  // must never let the OLDER reply overwrite the newer snapshot — for
  // the import-dir claim (claimedImportPaths) a stale jobs reply would
  // hold or release claims off a superseded job row. Non-reactive on
  // purpose — it is not state.
  let jobsGen = 0;

  // The job list and the first match page are two reads, each drawn the moment it lands (owner ruling:
  // nothing holds first paint). Between the two replies a job that is handed off to its match row can show
  // in both tables or in neither for one moment; each snapshot is still assigned whole.
  // listReady / jobsReady: that read's current reply has settled (value or failure). The table shows skeleton
  // rows until the page has settled, and the "No matches yet" claim waits for both.
  let listReady = $state(false);
  let jobsReady = $state(false);
  function refreshLibrary() {
    const jGen = ++jobsGen;
    const lGen = ++listGen;
    const issued = jobsApplied;
    load
      .track(listJobs(), libKey(), (nextJobs) => {
        if (jGen === jobsGen) applyJobs(nextJobs);
      })
      .catch((e) => {
        if (jGen === jobsGen) error = errText(e);
      })
      .finally(() => {
        if (jGen === jobsGen) jobsReady = true;
      });
    return load
      .track(
        listMatchesPage('', sortKey, desc, 0, PAGE_SIZE, { map: mapFilter, player: playerFilter }),
        libKey(),
        (page) => {
          if (lGen !== listGen) return;
          setMatches((page && page.rows) || [], issued);
          hasNext = !!(page && page.hasNext);
          applyRosters(page && page.rosters);
          error = '';
        },
      )
      .catch((e) => {
        if (lGen === listGen) error = errText(e);
      })
      .finally(() => {
        if (lGen === listGen) listReady = true;
      });
  }

  // The row list's writers. applyJobs takes a jobs reply whole and records which finished imports
  // the page does not show yet (held). setMatches takes a page reply whole; a page requested after
  // a jobs reply is authoritative for the rows that reply held, so those are dropped. A sort or
  // filter change (resetPins) releases the pinned rows into the new order.
  function applyRows() {
    const r = deriveLibraryRows(rowState, { jobs, matches, held, filtered: searching, starting });
    rowState = { links: r.links, pins: r.pins, aliases: r.aliases };
    starting = r.starting;
    libRows = r.rows;
  }
  function applyJobs(next) {
    held = nextHeld(held, inFlightPrev, next, new Set(matches.map((m) => m.id)), jobsApplied + 1);
    inFlightPrev = inFlightIds(next);
    jobsApplied++;
    jobs = next;
    finishedPts = settleFinished(finishedPts, next);
    finishedLive = finishedPts;
    applyRows();
  }
  function setMatches(rows, issued, resetPins = false) {
    matches = rows;
    for (const [id, h] of held) if (h.seen <= issued) held.delete(id);
    if (resetPins) rowState = { ...rowState, pins: [] };
    applyRows();
  }

  async function refreshJobs() {
    const gen = ++jobsGen;
    try {
      await load.track(listJobs(), libKey(), (next) => {
        if (gen === jobsGen) applyJobs(next);
      });
    } catch (e) {
      if (gen === jobsGen) error = errText(e);
    } finally {
      if (gen === jobsGen) jobsReady = true;
    }
  }

  // Mount: jobs + import-dir scan + the facet suggestion sources + event
  // subscriptions. The initial list load comes from the debounced effect
  // above (fires once on mount). Suggestion failures are swallowed — a
  // missing suggestion list degrades to "no dropdown", never to an error
  // banner, because the facets themselves still work as LIKE filters.
  $effect(() => {
    let live = true;
    refreshJobs();
    // Post-paint, not inline: the first scan is the expensive one (see
    // scheduleDemoScan) and must not sit between the reads above and the
    // first paint.
    scheduleDemoScan(0);
    listMapNames()
      .then((names) => {
        if (live) mapNames = names || [];
      })
      .catch((e) => {
        if (live) error = errText(e);
      });
    listPlayers('')
      .then((rows) => {
        if (live) libPlayers = listedPlayers(rows) || [];
      })
      .catch((e) => {
        if (live) error = errText(e);
      });
    const offs = [
      subscribeJobProgress((snap) => {
        finishedPts = retainFinished(finishedPts, livePts, snap);
        finishedLive = finishedPts;
        livePts = snap;
        jobProgress = snap;
      }),
      // Scan progress (spectra:scan-progress): the import-dir panel's ONE
      // StatusChip rides this — progress 0 = the walk phase's indeterminate
      // spinner, a real fraction while the backend hashes. Pure progress:
      // it changes no row, so it stays OUT of services.js's read-cache
      // invalidation list (the spectra:asset-progress rule).
      onEvent('spectra:scan-progress', (p) => {
        scanProgress = p && typeof p.progress === 'number' ? p.progress : 0;
      }),
      onJobDone((d) => {
        // The import-dir table settles LOCALLY on a terminal job — NO
        // rescan (owner ruling 2026-11-18: scans are mount/Refresh/
        // delete only). Success splices the path out of demoFiles (the
        // file is imported now — the claim releases at this terminal
        // status, so without the splice the click-time snapshot would
        // flash the row back); failure/cancel re-inserts the row the
        // Import click spliced out — it returns beside the problem
        // banner, scan-free. Settled once synchronously (before the
        // jobs read below can release the claim) and once after it
        // lands (backstop: a job-done that beats the post-enqueue jobs
        // read — settleImportDirRow is idempotent).
        if (d) settleImportDirRow(d);
        importNotice.jobDone(d);
        refreshJobs().then(() => {
          if (d) settleImportDirRow(d);
        });
        refreshList();
        // Freshly imported match → warm ITS header: the user's probable
        // next click (rung 1). Ordering is safe BY CONSTRUCTION: the
        // read-cache flush listeners register at services.js module load,
        // before this view-side subscription, so the flush has already
        // happened by the time this runs and the warm below re-fetches
        // fresh — never re-caching pre-flush data. `force` skips the
        // hover's per-row throttle for the same reason.
        if (d && d.matchId) warmMatchHeader(d.matchId, true);
      }),
      onLibraryChanged(() => {
        refreshLibrary();
        // No demo-dir rescan here (owner ruling 2026-11-18): unrelated
        // library-changed events (a parse boundary, a status transition,
        // any other view's write) must never flash the import-dirs
        // table — it refreshes on mount, the Refresh button and match
        // deletion only.
      }),
      // Drop only reaches JS when the pointer is over an element with
      // data-file-drop-target (the drop zone below).
      // The CS2 data read locks the app (its dialog is up): a drop meanwhile is
      // ignored, and Go refuses the same import (WindowFilesDropped).
      onAssetRun((snap) => {
        cs2ReadActive = !!snap?.active;
      }),
      onFilesDropped((data) => {
        const files = data && data.files;
        if (cs2ReadActive) return;
        if (files && files.length) doImportPaths(files);
      }),
    ];
    return () => {
      live = false;
      cancelDemoScan(); // no scan may fire after the view is gone
      offs.forEach((off) => off());
    };
  });

  // Any narrowing beyond "the whole library": a structured facet (the
  // Library's only search now). Drives the empty state — a filtered-out
  // library must offer the "no match" message, never "No matches yet" —
  // and its text (see filterSummary).
  const searching = $derived(!!(mapFilter.trim() || playerFilter.trim()));

  const filterSummary = $derived.by(() => {
    const parts = [];
    if (mapFilter.trim()) parts.push(`map “${mapFilter.trim()}”`);
    if (playerFilter.trim()) parts.push(`player “${playerFilter.trim()}”`);
    return parts.join(' + ');
  });

  // Recent import problems (importproblems.js): the live problems not yet dismissed. The
  // dismissal mark is a kvstore pref, so it survives a restart. problemMark stays undefined until
  // that pref is read: the panel waits for it, so a dismissed panel never flashes at launch.
  let problemMark = $state(undefined);
  $effect(() => {
    let live = true;
    getPref(PROBLEMS_PREF)
      .then((v) => {
        if (live) problemMark = parseDismissed(v);
      })
      .catch(() => {
        if (live) problemMark = null;
      });
    return () => {
      live = false;
    };
  });
  const problemsUnseen = $derived(
    problemMark === undefined ? [] : unseenProblems(problemEntries(jobs, matches), problemMark),
  );
  function dismissProblems() {
    const next = dismissMark(problemMark, problemsUnseen);
    problemMark = next;
    setPref(PROBLEMS_PREF, next).catch((e) => (error = errText(e)));
  }

  // The row's job: the list's job overlaid with its live point (jobview.js liveJobView). After
  // job-done the retained point stands until the list settles the job.
  function jobView(j) {
    const live = jobProgress.get(j.id);
    return live ? liveJobView(j, live) : liveJobView(j, finishedLive.get(j.id), true);
  }

  // The row chip's bar is the job's stage-local point (StagePoint restarts at
  // each phase, so the bar fills once per phase; the percent beside it is that
  // phase's). Before the first live event (a reload) the job-wide point stands.
  function rowBarPoint(l) {
    return typeof l.stagePoint === 'number' ? l.stagePoint : l.progress;
  }

  // The row list is libRows (applyRows). A row without a match yet is a pending import; its live
  // job is merged here, per row, at render time.
  const pendingImports = $derived(libRows.filter((r) => !r.match));

  // The queue's chip vocabulary for a job-only row: the same words a match row uses while the job
  // runs (queued / parsing), so the handoff to the match row changes nothing on screen.
  function jobChipStatus(j) {
    if (j.status === 'running') return 'parsing';
    if (j.status === 'done') return 'ready';
    return j.status;
  }

  // The import-dir card's CLAIM (owner, 2026-11-17): a scanned path is
  // held off this card while an import job over it is NON-TERMINAL
  // (queued/running) — claimed at enqueue, released only when the job
  // reaches a terminal status or a rescan confirms the file is gone.
  // Keyed on the job's STATUS, never on matchId: at the copy→parse
  // boundary the job gains its match row (CreateMatchRow + SetJobMatch)
  // and its synthetic row above correctly disappears, but the claim must
  // hold for the whole job — the click-time scan still lists the pending
  // file (the backend lists it and only flags it), so a `!matchId`
  // claim lets the row flash back for SCAN_DEBOUNCE_MS until the trailing
  // rescan recognized the file as imported. Keyed by the exact path
  // string the pipeline stores: the dir row's Import hands the same
  // string to importPaths, and Enqueue dedupes on it. A failure/cancel
  // before a match row exists turns the job terminal → the row
  // legitimately returns with the problem banner.
  const claimedImportPaths = $derived(
    new Set(
      jobs
        .filter((j) => j.kind === 'import' && (j.status === 'queued' || j.status === 'running'))
        .map((j) => j.path),
    ),
  );

  // The rows the import-dir table renders: every scanned file EXCEPT
  // the claimed ones — a claimed file shows only as its job in the
  // table above (the synthetic row while it has no match row, its match
  // row once that lands), never on both tables at once.
  const demoRows = $derived(demoFiles.filter((f) => !claimedImportPaths.has(f.path)));

  // Cancel vs Remove: one backend call (cancelJob), two labels — a
  // queued job is waiting in line (Remove takes it out), a running one
  // is being worked (Cancel stops it). Both live in the strings catalog:
  // the row buttons are icon-only, so the label is the button's
  // aria-label and the title rides its tooltip.
  function cancelLabel(status) {
    return status === 'queued' ? S.library.removeLabel : S.library.cancelLabel;
  }

  function cancelTitle(status) {
    return status === 'queued' ? S.library.removeTitle : S.library.cancelTitle;
  }

  // Cancel/Remove on any Library row (match row, synthetic import row,
  // import-dir row): after it lands the row must be usable again — the
  // backend restores/hands back the match state (see library.Cancel).
  async function onCancelJob(id, ev) {
    ev.stopPropagation();
    try {
      await cancelJob(id);
      await refreshJobs();
      await refreshList();
      // No demo-dir rescan (owner ruling 2026-11-18): a cancelled
      // import's row returns through settleImportDirRow (job-done),
      // never through a scan.
    } catch (e) {
      error = errText(e);
    }
  }

  async function doImport() {
    importError = '';
    try {
      const sel = await importDialog();
      if (sel && sel.length) await doImportPaths(sel);
    } catch (e) {
      importError = errText(e);
    }
  }

  // Starting rows (owner's ruling, with the hand-over rule): the row leaves the import-dir table
  // at click time, and this view draws its job's row at the same moment, under the click's key.
  // The entries are bound to their jobs as the enqueue reply and the jobs reads land (either order);
  // an entry the call settles without a job is dropped here, and the caller restores the dir row.
  // Returns { ok, unbound }: unbound counts the entries that settled without a job.
  function dropCall(call) {
    starting = starting.filter((e) => e.call !== call);
    applyRows();
  }
  async function doImportPaths(paths) {
    importError = '';
    const call = ++callSeq;
    // The newest job id at the click: a job created after this is the click's own (see libraryrows).
    const after = jobs.reduce((m, j) => Math.max(m, j.id), 0);
    const entries = paths.map((path) => ({ key: 's:' + ++startSeq, path, after, jobId: 0, call }));
    starting = [...starting, ...entries];
    applyRows();
    let ids = [];
    try {
      ids = (await importPaths(paths)) || [];
    } catch (e) {
      // The existing error path — the banner at the top of the view.
      // The return value tells callers the enqueue failed (the
      // import-dir row restores itself on false; owner, 2026-11-17).
      importError = errText(e);
      dropCall(call);
      return { ok: false, unbound: entries.length };
    }
    // The reply names one job per path, in argument order: bind each entry by its id.
    starting = starting.map((e) => {
      if (e.call !== call) return e;
      const i = entries.findIndex((x) => x.key === e.key);
      return i >= 0 && ids[i] ? { ...e, jobId: ids[i] } : e;
    });
    applyRows();
    // Each refresh catches internally (error/demoError slots), so only
    // importPaths can fail the call — same behavior as the old single
    // try, with the outcome now reported to the caller. No demo-dir
    // rescan here (owner ruling 2026-11-18): the row left the table at
    // click time (doImportFile) and the claim keeps it out while the
    // job runs; job-done settles it locally.
    await refreshJobs();
    await refreshList();
    const unbound = starting.filter((e) => e.call === call).length;
    dropCall(call);
    return { ok: true, unbound };
  }

  // Rescan the configured import dirs (Settings → "Import dirs"). The
  // backend hashes only files it has never seen (bounded per scan) and
  // caches every hash by path+size+mtime, so repeat scans are stat-only;
  // force drops the frontend read cache first (the Refresh button — a
  // demo downloaded while the app was open is not announced by any
  // event). A first scan is NOT cheap (the walk can stream up to 2 GiB
  // through sha256 inside the binding), so callers schedule it — see
  // scheduleDemoScan below — instead of running it inline.
  //
  // Scan scheduling (owner ruling 2026-11-18: manual-only): the import
  // dirs are rescanned on exactly THREE triggers — the mount scan, the
  // Refresh button and match deletion (onDelete) — and NEVER on
  // job/parse transitions: spectra:job-done and spectra:library-changed
  // refetch jobs + list only (the table settles locally through
  // settleImportDirRow / doImportFile's splice), because a mid-parse
  // rescan only flashes the panel and a scan cannot see a mid-parse
  // demo anyway. scheduleDemoScan stays the mount scan's scheduler (a
  // TRAILING debounce, delay 0 via requestIdleCallback where available,
  // so first paint never waits behind a folder walk) and coalesces any
  // overlapping request; explicit user actions (Refresh, match delete)
  // call refreshDemoFiles directly — their outcome is what the user
  // awaits.
  const SCAN_DEBOUNCE_MS = 300;
  let demoScanCancel = null; // cancels the ONE pending scheduled scan

  function cancelDemoScan() {
    if (demoScanCancel) {
      demoScanCancel();
      demoScanCancel = null;
    }
  }

  function scheduleDemoScan(delay = SCAN_DEBOUNCE_MS) {
    cancelDemoScan();
    const fire = () => {
      demoScanCancel = null;
      refreshDemoFiles();
    };
    if (delay <= 0 && typeof requestIdleCallback === 'function') {
      const h = requestIdleCallback(fire, { timeout: 1000 });
      demoScanCancel = () => cancelIdleCallback(h);
    } else {
      const h = setTimeout(fire, Math.max(0, delay));
      demoScanCancel = () => clearTimeout(h);
    }
  }

  async function refreshDemoFiles(force = false) {
    if (force) invalidate();
    if (demoScanInFlight) {
      // A scan is already running: don't pile up (the walk + stats are
      // cheap, but a rescan mid-scan would only return the same rows) —
      // remember the request and run it once the current scan lands, so
      // a scan request that arrived mid-scan is never lost.
      demoScanAgain = true;
      return;
    }
    demoScanInFlight = true;
    demoScanning = true;
    scanProgress = 0; // the walk phase's indeterminate point, until one lands
    try {
      demoFiles = await listDemoFiles();
      demoError = '';
    } catch (e) {
      demoError = errText(e);
    } finally {
      demoScanInFlight = false;
      demoScanning = false;
      if (demoScanAgain) {
        demoScanAgain = false;
        refreshDemoFiles();
      }
    }
  }

  // Import one demo straight from the import-dir list: the same
  // pipeline as the Import… dialog and drag-and-drop (hash dedupe decides
  // duplicates, the row indicator shows progress).
  //
  // Transfer (owner, 2026-11-17): the row leaves THIS table at click
  // time — spliced out synchronously, before the enqueue is awaited, so
  // the queued job appearing in the table above never has a twin here
  // (demoRows keeps it out once the jobs snapshot knows the path). If
  // the enqueue fails, the row is put back at its old index — a failed
  // import never silently swallows the row (the error banner says why).
  // The spliced row is also remembered (splicedImportRows) so a job that
  // fails LATER puts it back without a rescan (settleImportDirRow) —
  // owner ruling 2026-11-18: no scan fires on job transitions.
  async function doImportFile(f, ev) {
    ev.stopPropagation();
    const at = demoFiles.findIndex((x) => x.path === f.path);
    if (at >= 0) {
      demoFiles.splice(at, 1);
      splicedImportRows.set(f.path, { file: f, at });
    }
    const res = await doImportPaths([f.path]);
    const back = !res.ok || res.unbound > 0; // no job for the file: the row comes back
    if (back && at >= 0 && !demoFiles.some((x) => x.path === f.path)) {
      demoFiles.splice(Math.min(at, demoFiles.length), 0, f);
      splicedImportRows.delete(f.path); // no job will ever settle this entry
    }
  }

  // settleImportDirRow — the import-dirs table's job-done settlement
  // (owner ruling 2026-11-18: NO rescan on job/parse transitions; the
  // scan triggers are mount / the Refresh button / match deletion). The
  // path comes from the jobs snapshot the row was claimed from (the job
  // was NON-TERMINAL there — that claim is what held the row off the
  // card):
  //   done        → splice the path OUT of demoFiles: the file is
  //                 imported now (the scan would omit it anyway), so the
  //                 row must not flash back when the claim releases at
  //                 this terminal status;
  //   failed/cancelled → re-insert the row the Import click spliced out
  //                 (splicedImportRows) at its old index — the row
  //                 returns beside the problem banner, scan-free. A row
  //                 never spliced (Import… / drag-drop import) is still
  //                 in demoFiles and returns on its own when the claim
  //                 releases; a job not in the snapshot is not ours to
  //                 settle (the next scan settles it).
  // Idempotent: the job-done handler calls it once synchronously (before
  // the jobs read can release the claim — no flash frame) and once after
  // that read lands (the backstop for a job-done that beat the
  // post-enqueue jobs read).
  function settleImportDirRow(d) {
    const j = jobs.find((x) => x.id === d.jobId && x.kind === 'import');
    if (!j || !j.path) return;
    if (d.status === 'done') {
      splicedImportRows.delete(j.path);
      const at = demoFiles.findIndex((x) => x.path === j.path);
      if (at >= 0) demoFiles.splice(at, 1);
      return;
    }
    const stashed = splicedImportRows.get(j.path);
    if (!stashed) return;
    splicedImportRows.delete(j.path);
    if (!demoFiles.some((x) => x.path === j.path)) {
      demoFiles.splice(Math.min(stashed.at, demoFiles.length), 0, stashed.file);
    }
  }

  // Delete an import-dir demo from disk — always behind a confirmation,
  // and the backend re-checks the path (a demo file under a configured
  // import dir, never the data dir, never a library match's stored path)
  // before removing anything.
  async function onDeleteFile(f, ev) {
    ev.stopPropagation();
    notice = '';
    const ok = await confirmDlg?.ask({
      title: 'Delete from disk?',
      message: `Permanently deletes ${basename(f.path)} from ${f.root}. This cannot be undone.`,
      confirmLabel: 'Delete from disk',
    });
    if (!ok) return;
    try {
      await deleteDemoFile(f.path);
      // The row leaves WITH the file — a local splice of exactly this
      // row, not a rescan (owner ruling 2026-11-18: the table refreshes
      // manually only; this delete changed one row and the frontend
      // knows which).
      const at = demoFiles.findIndex((x) => x.path === f.path);
      if (at >= 0) demoFiles.splice(at, 1);
      notice = `Deleted ${basename(f.path)} from disk.`;
    } catch (e) {
      demoError = errText(e);
    }
  }

  async function onReprocess(id, ev) {
    ev.stopPropagation();
    try {
      await reprocess(id);
      await refreshJobs();
      await refreshList();
    } catch (e) {
      error = errText(e);
    }
  }

  // Free the disk space Spectra's copy of a match's demo uses — the row
  // action behind copyState 'copied' (fs-derived, so it is only rendered
  // when a copy actually exists and the row is openable). Only the managed
  // copy under the app's data dir goes: the match, its sidecars and the
  // user's original file are untouched, and the row re-derives its state
  // (external / missing) on the next list load.
  async function onFreeCopy(m, ev) {
    ev.stopPropagation();
    notice = '';
    // One confirm for one operation: the same copy a component's
    // spectra.freeDemoCopy asks (strings/library.js), byte count left to
    // the notice below and the row's own size column.
    const ok = await confirmDlg?.ask({
      title: S.library.freeCopyConfirmTitle,
      message: S.library.freeCopyConfirmMsg,
      confirmLabel: S.library.freeCopy,
    });
    if (!ok) return;
    try {
      const freed = await evictDemoCopy(m.id);
      // The byte figure only when the reply carries one; the row's own size column is not claimed as the amount.
      notice = typeof freed === 'number' ? `Freed ${fmtBytes(freed)}` : 'Demo copy freed';
      await refreshList();
    } catch (e) {
      error = errText(e);
    }
  }

  // The pinned throws a match delete also removes, as the first confirm's list: a heading
  // with the count, then one line per pin (at most PIN_LIST_MAX, then "and N more").
  const PIN_LIST_MAX = 6;
  function pinDeleteList(pins) {
    const items = pins.slice(0, PIN_LIST_MAX).map((p) => {
      const who = p.throwerName || p.thrower || '';
      const parts = [
        S.fill(S.library.deletePinBy, {
          kind: utilKindLabel(p.kind),
          thrower: who || S.library.deletePinNoThrower,
        }),
      ];
      if (p.round > 0) parts.push(S.fill(S.library.deletePinRound, { round: p.round }));
      if (p.zone) parts.push(p.zone);
      return parts.join(', ');
    });
    if (pins.length > PIN_LIST_MAX) {
      items.push(S.fill(S.library.deletePinsMore, { count: pins.length - PIN_LIST_MAX }));
    }
    return {
      heading: pins.length === 1 ? S.library.deletePinsOne : S.fill(S.library.deletePinsMany, { count: pins.length }),
      items,
    };
  }

  async function onDelete(m, ev) {
    ev.stopPropagation();
    notice = '';
    // The match's pins go with it, so the first dialog names them. A failed read stops the
    // delete: the user must not confirm a delete whose pinned throws they could not see.
    let pins;
    // Its notes go with it too, unless another copy of the demo still holds them; the confirm says which.
    let notes;
    try {
      pins = (await loadUtilityPins('')).filter((p) => p.matchId === m.id);
      notes = await matchNotesOnDelete(m.id);
    } catch (e) {
      error = errText(e);
      return;
    }
    const notesLine = !notes.records
      ? ''
      : notes.kept
        ? S.library.deleteNotesKept
        : notes.records === 1
          ? S.library.deleteNotesOne
          : S.fill(S.library.deleteNotesMany, { count: notes.records });
    if (
      !(await confirmDlg?.ask({
        title: 'Delete this match’s data?',
        message:
          'Removes everything Spectra saved for this match (rounds, events, voice, positions). ' +
          'The demo file itself is not touched.' +
          (notesLine ? ' ' + notesLine : ''),
        confirmLabel: 'Delete',
        list: pins.length ? pinDeleteList(pins) : null,
      }))
    ) {
      return;
    }
    // The "also delete the demo file?" prompt only makes sense when there
    // IS a managed copy to delete (copyState 'copied' — fs-derived at the
    // last list load): a skip-copied or already-evicted match has none,
    // and asking to delete a file that isn't ours would be a lie. Only
    // Spectra's OWN copy is ever removed — the backend reports
    // removedDemo=false when there is no managed copy, and the user's
    // original file is never ours to touch.
    let alsoFile = false;
    if (m.copyState === 'copied') {
      alsoFile = !!(await confirmDlg?.ask({
        title: 'Also delete the demo file?',
        message:
          'Deletes Spectra’s own imported copy of the demo from disk. ' +
          'Your original file is never touched.',
        confirmLabel: 'Delete demo file',
      }));
    }
    try {
      const removedDemo = await deleteMatch(m.id, alsoFile);
      // The shared pin set the Utility library follows still names this match's pins: re-read it
      // now, before the other refreshes, so a later failure cannot leave them listed.
      refreshUtilPins().catch(() => {});
      if (alsoFile && !removedDemo) {
        notice = 'The demo file was kept — Spectra only deletes the copy it imported.';
      }
      await refreshJobs();
      await refreshList();
      // Scan trigger (c) — match deletion (owner ruling 2026-11-18):
      // deleting a match brings its demo back here, and DeleteMatch
      // emits no event at all, so this path scans directly.
      await refreshDemoFiles();
    } catch (e) {
      error = errText(e);
    }
  }

  // A match row opens /match/:id — but only when there is a match view
  // to open. A queued/parsing row has no rounds/events yet, so the match
  // view would be an empty shell: those rows are NOT interactive — no
  // navigation on click/Enter, no focus stop (tabindex) and no pointer
  // affordance (.clickable). `failed` stays openable: the view shows the
  // failure state (the failed StatusChip carries match.error in its
  // title), and a reprocess failure keeps any previously extracted rows
  // on screen. The row's own Reprocess/Delete buttons stopPropagation on
  // click. While the row is NOT openable (parsing/queued) they do not
  // render AT ALL (owner, 2026-11-16 — the disabled pair read as dead;
  // before the first extract there is nothing to re-run or delete, and
  // mid-reparse the row is not actionable until the job resolves), so a
  // mid-job row's one control is its Cancel/Remove (the way out of the
  // state — see onCancelJob); with no job in the jobs snapshot such a
  // row has no buttons at all (a row no job owns is not actionable — no
  // fallback control is invented). Enter on a button must not navigate
  // the row either (the keydown bubbles up to the <tr>), hence the
  // target check in the keydown handler.
  // A row is actionable (its Re-parse/Delete controls) unless a job owns it.
  function isOpenable(m) {
    return m.status !== 'parsing' && m.status !== 'queued';
  }

  // Only a ready match is viewable: its extraction, analysis and sidecars have all landed. A
  // parsing, queued or failed row has no loadable Match view, so it is not a link.
  function isViewable(m) {
    return m.status === 'ready';
  }

  function openMatch(m) {
    if (!isViewable(m)) return;
    nav(`/match/${m.id}`);
  }

  // --- Match-header prefetch (loading ladder rung 1) --------------------------
  // Warming the FOUR reads the Match view's header effect fires when the
  // row is opened — getMatch, getRounds, getMatchSummary, getVoicePresence —
  // from the natural pre-click triggers: a row hover, and the job-done of a
  // freshly imported match (the probable next click). All four already go
  // through services.cachedRead, so this is fire-and-forget warming: the
  // click that follows awaits an already-running promise, and every spectra:*
  // data event flushes the cache, so a warm entry can never outlive its data.
  // Bail-outs (warming must stay cheap): only OPENABLE rows are warmed from
  // the pointer, and each row id warms at most once per WARM_MS — a pointer
  // sweeping the table can never fire per-mousemove — while the id memory
  // itself stays bounded. Failures are swallowed: this is speculative, and
  // the view's own reads still run and surface their errors.
  const WARM_MS = 3000;
  const warmAt = new Map(); // matchId -> last warm timestamp (per-row throttle)
  function warmMatchHeader(id, force = false) {
    if (!id) return;
    const now = Date.now();
    if (!force && now - (warmAt.get(id) || 0) < WARM_MS) return;
    if (warmAt.size > 512) warmAt.clear(); // bounded; rows re-warm cheaply
    warmAt.set(id, now);
    getMatch(id).catch(() => {});
    getRounds(id).catch(() => {});
    getMatchSummary(id).catch(() => {});
    getVoicePresence(id).catch(() => {});
  }

  // Team names for rows whose extract recorded no clan name: the page's
  // `rosters` map carries the roster rows for exactly those matches (the
  // ONE batched read — store.ListMatchesPage, replacing the pre-pagination
  // per-row getScoreboard fan-out), so the synthesis inputs land with the
  // list load itself: no second IPC call, no per-row cache keys. Derived
  // rosters cache per match id across windows (the list refreshes on every
  // search/sort); a match with NO roster (still parsing) gets no entry, so
  // its matchup stays "—" until a later window carries players.
  let synthPlayers = $state(new Map()); // matchId → roster rows

  function applyRosters(rosters) {
    if (!rosters) return;
    let next = null;
    for (const key of Object.keys(rosters)) {
      const id = Number(key);
      if (synthPlayers.has(id)) continue; // already resolved by an earlier window
      const players = listedPlayers(rosters[key]) || [];
      if (!players.length) continue; // no extracted players (parsing/failed row)
      (next ??= new Map(synthPlayers)).set(id, players);
    }
    // Only publish when something new arrived — reassigning an unchanged
    // map would churn every dependent render for nothing.
    if (next) synthPlayers = next;
  }

  // matchupTeams resolves the Matchup cell's two display names: the first
  // is the team that finished CT, the second the team that finished T
  // (teams rows are keyed by the side they finished on). Returns null while neither
  // source has answered (the cell then shows "—").
  function matchupTeams(m) {
    // Both demo clan names known: no need for the scoreboard fallback.
    if (m.ctName && m.tName) return { ct: m.ctName, t: m.tName };
    const players = synthPlayers.get(m.id);
    if (!players) return null; // fallback still loading
    if (!players.length) return null; // no extracted players (parsing/failed row)
    // Sides switch at halftime — these are team names, resolved per side
    // (demo name → team_<player> → bare side as a last resort).
    return teamNames({
      ctName: m.ctName || '',
      tName: m.tName || '',
      players,
    });
  }
</script>

<!-- The whole view is a file-drop target (data-file-drop-target): the
     native drop only reaches JS when the pointer is over it. -->
<div class="view" data-file-drop-target>
  <header class="view-header">
    <h1>{S.library.title}</h1>
    <button class="btn primary" onclick={doImport}
      ><span class="codicon codicon-file-add" aria-hidden="true"></span> {S.library.importButton}</button
    >
    <span class="muted">{S.library.dropHint}</span>
    <div class="spacer"></div>
    <!-- The Library's ONLY search controls, sitting where the free-text
         box used to be: the map + player facets, ANDed with each other
         (store.MatchListFilter). A filled input is an ACTIVE filter
         (accent border); each input's native × clears it, the button
         clears both. Values also arrive pre-set from the route query
         (#/library?map=&player= — the profile → library deep link), and
         each input offers suggestions drawn from the library itself
         (distinct maps / the profile list) without ever constraining
         what may be typed. The player facet carries no placeholder here:
         SuggestInput's kind="player" default is the standard
         "Search players..." hint (the same one Profiles wears). -->
    <div class="lib-filters" role="group" aria-label={S.library.filtersLabel}>
      <!-- Clear goes FIRST (L2): .lib-filters is a flex row, so DOM order
           IS visual order — the reset sits left of the facets it resets.
           Existing pins are position-agnostic; the order pin is in
           test/library.dom.mjs. -->
      {#if mapFilter || playerFilter}
        <!-- Icon-only clear (library-buttons wave, 2026-11-16): the
             visible word moved to aria-label — the tooltip keeps the
             longer hint, and the L2 "clear first" position is untouched. -->
        <button
          class="btn small ghost"
          title={S.library.clearFiltersTitle}
          aria-label={S.library.clearFilters}
          onclick={clearFilters}
        >
          <span class="codicon codicon-close" aria-hidden="true"></span>
        </button>
      {/if}
      <span class="lib-filter-field">
        <label class="field-label" for="lib-filter-map">{S.library.mapLabel}</label>
        <SuggestInput
            onerror={(e) => (error = errText(e))}
          id="lib-filter-map"
          inputClass="lib-filter"
          placeholder={S.library.mapPlaceholder}
          ariaLabel={S.library.mapAriaLabel}
          items={mapNames}
          bind:value={mapFilter}
          onselect={(m) => (mapFilter = m)}
        />
      </span>
      <span class="lib-filter-field">
        <label class="field-label" for="lib-filter-player">{S.library.playerLabel}</label>
        <SuggestInput
            onerror={(e) => (error = errText(e))}
          id="lib-filter-player"
          inputClass="lib-filter"
          kind="player"
          ariaLabel={S.common.searchPlayersAria}
          items={libPlayers}
          bind:value={playerFilter}
          onselect={(p) => (playerFilter = p.steamId || p.name)}
        />
      </span>
    </div>
    <!-- The view's help affordance (HelpButton.svelte): the header's
         LAST element, right of the .spacer and the facets it shares the
         row with — one `?`, primary chrome only. -->
    <HelpButton section="library" {openDocs} />
  </header>

  <!-- Sortable header cells (SortTh): label + active-direction arrow; the
       button is the whole header target (same styling as the scoreboard's). -->

  {#if importError}
    <p class="error" role="alert">{importError}</p>
  {/if}
  {#if error}
    <p class="error" role="alert">{error}</p>
  {/if}
  {#if notice}
    <p class="muted" role="status">{notice}</p>
  {/if}
  {#if importNoticeCount > 0}
    <p class="note-amber" role="status">
      {importNoticeCount === 1 ? S.library.importNoticeOne : S.fill(S.library.importNoticeMany, { n: importNoticeCount })}
      <button class="btn small" aria-label={S.library.dismissImportNotice} onclick={() => importNotice.dismiss()}>
        <span class="codicon codicon-close" aria-hidden="true"></span>
      </button>
    </p>
  {/if}

  {#if problemsUnseen.length > 0}
    <section class="panel problems" aria-label={S.library.problemsLabel}>
      <div class="row-between">
        <h2>{S.library.problemsHeading}</h2>
        <!-- The house icon-only ✕ (Match's warnings-dismiss shape). A
             new problem re-shows the panel (problemsUnseen above), so an
             error indication is dismissible, never permanently muted. -->
        <button
          class="btn small"
          aria-label={S.library.dismissProblems}
          title={S.library.dismissProblemsTitle}
          onclick={dismissProblems}
        >
          <span class="codicon codicon-close" aria-hidden="true"></span>
        </button>
      </div>
      {#each problemsUnseen as p (p.id)}
        <div class="problem-row">
          <StatusChip status={p.job.status} />
          {#if p.reparse}
            <span class="problem-kind">{S.library.problemReparse}</span>
          {/if}
          <span class="mono path" title={p.file}>{p.name}</span>
          <span class="error-text">{p.job.error || S.library.noDetails}</span>
        </div>
      {/each}
    </section>
  {/if}

  <div class="dropzone">
    <!-- The body draws at once: no first-load hold (busy is only a refresh of rows already on screen). -->
    <LoadBox tag="div" class="lib-body" busy={load.busy && listReady} key={load.key} name="view:library">
    {#if listReady && jobsReady && matches.length === 0 && jobs.length === 0 && starting.length === 0 && !searching && !error}
      <!-- Honesty gate: a FAILED list load must not also claim the
           library is empty (error above is the truth about why nothing
           is here); the claim returns when a retry clears it. -->
      <div class="empty">
        <p class="empty-title" role="status">{S.library.emptyStateTitle}</p>
        <!-- No Import… button here: the header already owns the one
             import action (top-left of this view) — the copy points at
             it instead of duplicating it. -->
        <p class="muted">
          {S.library.emptyLead}<span class="mono"
            >{S.library.demExt}</span
          > / <span class="mono">{S.library.demZstExt}</span>{S.library.emptyTail}
        </p>
      </div>
    {:else}
      <DataTable class="lib-table">
        {#snippet thead()}
          <tr>
            <SortTh label={S.library.thMap} active={sortKey === 'map'} {desc} onclick={() => toggleSort('map')} />
            <th scope="col">{S.library.thMatchup}</th>
            <SortTh label={S.library.thWScore} cls="num" active={sortKey === 'winner_score'} {desc} onclick={() => toggleSort('winner_score')} />
            <SortTh label={S.library.thLScore} cls="num" active={sortKey === 'loser_score'} {desc} onclick={() => toggleSort('loser_score')} />
            <SortTh label={S.library.thRounds} cls="num" active={sortKey === 'rounds'} {desc} onclick={() => toggleSort('rounds')} />
            <SortTh label={S.library.thDuration} cls="num" active={sortKey === 'duration'} {desc} onclick={() => toggleSort('duration')} />
            <SortTh label={S.library.thSize} cls="num" active={sortKey === 'size'} {desc} onclick={() => toggleSort('size')} />
            <SortTh label={S.library.thImported} active={sortKey === 'extracted_at'} {desc} onclick={() => toggleSort('extracted_at')} />
            <!-- Status is a reserved-width column (lib-status-col): its chip
                 carries a live progress bar + stage text whose length changes
                 on every parse stage, and an auto table would resize the whole
                 row each time — the column reserves its widest content instead
                 (style.css, "Library: reserved column widths"). Every cell is
                 `stacked`: the chip on one line, the stage and percent under it,
                 so the reserved width is the longer line, not the sum. -->
            <SortTh label={S.library.thStatus} cls="lib-status-col" active={sortKey === 'status'} {desc} onclick={() => toggleSort('status')} />
            <th scope="col"><span class="sr-only">{S.library.thActions}</span></th>
          </tr>
        {/snippet}
        {#snippet tbody()}
          <!-- One row list (libraryrows.js): an import is ONE keyed <tr> from enqueue to ready. Its
               key is the job's, so the same node carries it from the job-only row (no match row yet)
               into its match row; cells fill in as the match lands and the layout never changes. -->
          {#each libRows as row (row.key)}
            {const m = $derived(row.match)}
            {const live = $derived(row.job ? jobView(row.job) : null)}
            {const activeJob = $derived(!row.starting && live && (live.status === 'queued' || live.status === 'running') ? live : null)}
            {const neverExt = $derived(m ? neverExtracted(m.extractedAt) : true)}
            {const rowPath = $derived((m && m.path) || (live && live.path) || '')}
            {const matchNames = $derived(m ? matchupTeams(m) : null)}
            {const mapIcon = $derived(m ? mapIconURL(m.map, iconManifest) : null)}
            <!-- The Matchup cell's names and both score cells share ONE colour rule: every colour on
                 this row is the side's own team colour through teamClass (team-a or team-b; A/B is set
                 by the side the team finished on). Sides switch at halftime, so this never flips
                 mid-match. -->
            {const winnerSide = $derived(m ? m.winnerTeam || '' : '')}
            {const loserSide = $derived(winnerSide ? (winnerSide === 'ct' ? 't' : 'ct') : '')}
            <tr
              data-pending-import={m ? null : ''}
              class={{ clickable: !!m && isViewable(m) }}
              onclick={m ? () => openMatch(m) : undefined}
              onkeydown={m ? (e) => e.key === 'Enter' && e.target === e.currentTarget && openMatch(m) : undefined}
              onmouseenter={m ? () => { if (isViewable(m)) warmMatchHeader(m.id); } : undefined}
              tabindex={m && isViewable(m) ? 0 : undefined}
            >
              <td class="lib-map-cell">{#if mapIcon}<img class="lib-map-icon" src={mapIcon} alt="" aria-hidden="true" />{/if}{m ? m.map || '—' : '—'}</td>
              <!-- The file name stays in Matchup until the team names are known: a job-only row, a
                   never-extracted row and an in-flight row all show it; a finished row with names shows
                   them. The name rides the SAME truncation every demo name in this view uses (lib-demo-name). -->
              <td class="lib-matchup-cell">
                {#if rowPath && (!m || neverExt)}
                  <span class="mono lib-demo-name" title={rowPath}>{basename(rowPath)}</span>
                {:else if matchNames}
                  <span class="lib-team {teamClass('ct')}">{matchNames.ct}</span> vs <span class="lib-team {teamClass('t')}">{matchNames.t}</span>
                {:else if rowPath && activeJob}
                  <span class="mono lib-demo-name" title={rowPath}>{basename(rowPath)}</span>
                {:else}
                  —
                {/if}
              </td>
              <!-- Split score columns: W = max(scoreCT, scoreT), L =
                   min() — the composite "13–9" line had no meaningful
                   single sort order, each axis does (winner_score /
                   loser_score in matchListSort). Colour is the row rule
                   stated above: BOTH cells carry their team's colour
                   through teamClass (the winner's / the loser's team). A draw has no winner or loser, so both cells
                   stay neutral, and a never-extracted row shows "—" in
                   both (the extracted_at gate above). -->
              <td class="num">
                {#if !m || neverExt}
                  —
                {:else}
                  <span class={teamClass(winnerSide)}>{Math.max(m.scoreCT, m.scoreT)}</span>
                {/if}
              </td>
              <td class="num">
                {#if !m || neverExt}
                  —
                {:else}
                  <span class={teamClass(loserSide)}>{Math.min(m.scoreCT, m.scoreT)}</span>
                {/if}
              </td>
              <td class="num">{!m || neverExt ? '—' : m.realRounds}</td>
              <td class="num">{!m || neverExt ? '—' : fmtDuration(m.durationS)}</td>
              <td class="num lib-nowrap">{m ? fmtBytes(m.size) : '—'}</td>
              <!-- fmtDate owns the placeholder: a row that has not been extracted yet (NULL extracted_at →
                   Go zero time) renders "—", never a year-0001 date. -->
              <td class="lib-nowrap">{m ? fmtDate(m.extractedAt) : '—'}</td>
              <td class="lib-status-col">
                {#if !m}
                  <StatusChip
                    stacked
                    status={jobChipStatus(live)}
                    progress={activeJob ? rowBarPoint(live) : null}
                    stage={activeJob ? live.stage : ''}
                    title={row.job.error || ''}
                  />
                {:else if m.status === 'parsing' || m.status === 'queued'}
                  <StatusChip
                    stacked
                    status={m.status}
                    progress={live ? (rowBarPoint(live) ?? null) : null}
                    stage={live ? (live.stage ?? '') : ''}
                    title={m.error || ''}
                  />
                {:else if m.status === 'failed'}
                  <StatusChip stacked status="failed" title={m.error || S.library.importFailed} />
                {:else}
                  <StatusChip stacked status="ready" />
                {/if}
              </td>
              <td class="row-actions" onclick={(e) => e.stopPropagation()}>
                <!-- Cancel/Remove exists only while a job owns this row (a queued import or reprocess, a
                     running parse) — the one control that unlocks it again. -->
                {#if activeJob}
                  <button
                    class="btn small"
                    title={cancelTitle(activeJob.status)}
                    aria-label={cancelLabel(activeJob.status)}
                    onclick={(e) => onCancelJob(activeJob.id, e)}
                  >
                    <span class="codicon codicon-close" aria-hidden="true"></span>
                  </button>
                {/if}
                <!-- Re-parse/Free copy/Delete render ONLY while a match row is openable (ready/failed). A
                     job-only row has no match to act on. -->
                {#if m && isOpenable(m)}
                  <button
                    class="btn small"
                    disabled={!isOpenable(m)}
                    title={!isOpenable(m)
                      ? S.library.availableAfterParse
                      : S.library.reparseTitle}
                    aria-label={S.library.reparseLabel}
                    onclick={(e) => onReprocess(m.id, e)}
                  >
                    <span class="codicon codicon-sync" aria-hidden="true"></span>
                  </button>
                  <!-- Free copy: rendered only while the fs-derived state says a managed copy exists. -->
                  {#if m.copyState === 'copied'}
                    <button
                      class="btn small"
                      title={S.library.freeCopyTitle}
                      aria-label={S.library.freeCopy}
                      onclick={(e) => onFreeCopy(m, e)}
                    >
                      <span class="codicon codicon-trash" aria-hidden="true"></span>
                    </button>
                  {/if}
                  <button
                    class="btn small danger"
                    disabled={!isOpenable(m)}
                    title={!isOpenable(m)
                      ? S.library.availableAfterParse
                      : S.library.deleteMatchTitle}
                    aria-label={S.library.deleteLabel}
                    onclick={(e) => onDelete(m, e)}
                  >
                    <span class="codicon codicon-trash" aria-hidden="true"></span>
                  </button>
                {/if}
              </td>
            </tr>
          {/each}
          <!-- Skeleton rows hold the table's shape until the first page lands (the rows fill in over them). -->
          {#if !listReady}
            {#each [0, 1, 2, 3, 4] as r (r)}
              <tr class="lib-skel" aria-hidden="true">
                {#each [0, 1, 2, 3, 4, 5, 6, 7, 8, 9] as c (c)}
                  <td><span class="lib-skel-bar"></span></td>
                {/each}
              </tr>
            {/each}
          {/if}
        {/snippet}
      </DataTable>
      <!-- Honesty gate (twin of the dropzone's above): while the failure
           is on screen, no empty claim may stand in for it — the error IS
           why the table has no rows. -->
      {#if listReady && jobsReady && matches.length === 0 && pendingImports.length === 0 && !error}
        <div class="empty">
          <p class="muted" role="status">
            {searching
              ? `No matches match ${filterSummary}.`
              : S.library.noMatchesYet}
          </p>
        </div>
      {/if}
      <!-- Keyset pagination footer: only while another window exists
           (backend hasNext). Appends the next PAGE_SIZE rows below the
           ones already shown — jobs and dir sections are unaffected. -->
      {#if hasNext}
        <div class="row-between">
          <span class="muted" role="status">{S.library.showingPrefix}{matches.length}{S.library.showingSuffix}</span>
          <button class="btn" disabled={loadingMore} onclick={loadMore}>
            {loadingMore ? S.library.loadingMore : S.library.loadMore}
          </button>
        </div>
      {/if}
    {/if}
    </LoadBox>
  </div>

  <!-- Import dirs: .dem / .dem.zst files under the dirs configured in
       Settings → "Import dirs" that are not in the library yet — the
       backend omits recognised imports and zero-byte files, so deleting
       a match brings its demo back here. One Import button per row runs
       the ordinary pipeline (hash dedupe, row status chip); a file a
       live import job claims is NOT listed here — it lives only as its
       job row in the table above (demoRows, claimedImportPaths), and
       clicking Import takes the row out at once (doImportFile).
       Delete from disk removes the file itself, behind a confirmation. -->
  <section class="panel" aria-label={S.library.demosLabel}>
    <div class="row-between">
      <h2>{S.library.demosHeading}</h2>
      <!-- Icon-only rescan (library-buttons wave, 2026-11-16): the
           visible word "Refresh" moves to aria-label, so the guide's
           "a Refresh to rescan" claim stays true — the tooltip keeps the
           longer hint. -->
      <button
        class="btn small"
        disabled={demoScanning}
        title={S.library.rescanTitle}
        aria-label={S.library.refresh}
        onclick={() => refreshDemoFiles(true)}
      >
        <span class="codicon codicon-refresh" aria-hidden="true"></span>
      </button>
    </div>
    <p class="muted">
      {S.library.importDirsNote}
    </p>
    {#if demoError}
      <p class="error" role="alert">{demoError}</p>
    {/if}
    {#if demoScanning && demoRows.length === 0}
      <!-- The scan's ONE progress widget (StatusChip — block mode: the
           centered ring/spinner + details underneath that PRODUCT.md
           "### Defaults" requires OUTSIDE a table cell). spectra:scan-progress
           drives `progress`. 0 = the walk phase, which has no honest
           denominator → the spinner; a real byte fraction while the
           backend hashes → the ring. Never a second bar, never a
           fabricated "0%". -->
      <p class="muted" role="status">
        <StatusChip block progress={scanProgress} detail={S.library.scanningDetail} />
      </p>
    {:else if demoRows.length === 0}
      <p class="muted" role="status">
        {S.library.noDemosFound}
      </p>
    {:else}
      <DataTable class="lib-table">
        {#snippet thead()}
          <tr>
            <th scope="col">{S.library.thDemo}</th>
            <th scope="col">{S.library.thFolder}</th>
            <th scope="col" class="num">{S.library.thSize}</th>
            <th scope="col">{S.library.thModified}</th>
            <!-- The import-dir table's status column is the SAME reserved
                 column as the match table's (lib-status-col). -->
            <th scope="col" class="lib-status-col">{S.library.thLibrary}</th>
            <th scope="col"><span class="sr-only">{S.library.thActions}</span></th>
          </tr>
        {/snippet}
        {#snippet tbody()}
          {#each demoRows as f (f.path)}
            <!-- A live import job for this path never renders here
                 (demoRows filters claimedImportPaths) — the file shows
                 only as its job above (the synthetic row until its match
                 row lands), so it is never on both tables
                 (owner, 2026-11-17; was: an in-place flip to the job
                 chip). -->
            <tr>
              <td>
                <span class="mono lib-demo-name" title={f.path}>{basename(f.path)}</span>
              </td>
              <td>
                <span class="mono lib-demo-root" title={f.root}
                  >{basename(f.root) || f.root}</span
                >
              </td>
              <td class="num">{fmtBytes(f.size)}</td>
              <td>{fmtDate(f.modTime)}</td>
              <td class="lib-status-col">
                <span
                  class="chip idle"
                  title={f.hashed
                    ? S.library.notInLibrary
                    : S.library.notComparedTitle}
                  >{S.library.notImported}</span
                >
              </td>
              <td class="row-actions" onclick={(e) => e.stopPropagation()}>
                <button
                  class="btn small primary"
                  title={S.library.importRowTitle}
                  aria-label={S.library.importRow}
                  onclick={(e) => doImportFile(f, e)}
                >
                  <span class="codicon codicon-file-add" aria-hidden="true"></span>
                </button>
                <button
                  class="btn small danger"
                  title={S.library.deleteDemoFileTitle}
                  aria-label={S.library.deleteFromDisk}
                  onclick={(e) => onDeleteFile(f, e)}
                >
                  <span class="codicon codicon-trash" aria-hidden="true"></span>
                </button>
              </td>
            </tr>
          {/each}
        {/snippet}
      </DataTable>
    {/if}
  </section>

  <ConfirmDialog bind:this={confirmDlg} />
</div>
