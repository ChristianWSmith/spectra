<script>
  import { onMount, onDestroy, flushSync, tick } from 'svelte';
  import { AppService } from '../bindings/github.com/ChristianWSmith/spectra';
  import { getPref, setPref, onAssetsChanged } from './lib/services.js';
  import { scheduleSoundWarm, resetSoundBank } from './lib/replay/soundbank.js';
  import { invalidateTiles } from './lib/components/radartiles.js';
  import { setSizeStore, loadSizes } from './lib/componentruntime/sizememory.js';
  // Component heights persist as one preference (layout_sizes), read once at startup.
  setSizeStore({ load: () => getPref('layout_sizes'), save: (v) => setPref('layout_sizes', v) });
  loadSizes();
  import Library from './lib/views/Library.svelte';
  import Match from './lib/views/Match.svelte';
  import Replay from './lib/views/Replay.svelte';
  import Settings from './lib/views/Settings.svelte';
  import Builder from './lib/views/Builder.svelte';
  import ReportsBuilder from './lib/views/ReportsBuilder.svelte';
  import ComponentBuilder from './lib/views/ComponentBuilder.svelte';
  import AnalysisPrimitives from './lib/views/AnalysisPrimitives.svelte';
  import SqlConsole from './lib/views/SqlConsole.svelte';
  import Profiles from './lib/views/Profiles.svelte';
  import Maps from './lib/views/Maps.svelte';
  import UtilityLibrary from './lib/views/UtilityLibrary.svelte';
  import MapView from './lib/views/MapView.svelte';
  import MapPackPrompt from './lib/components/MapPackPrompt.svelte';
  import CrashNotice from './lib/components/CrashNotice.svelte';
  import { crashNotice, loadCrashNotice } from './lib/crashnotice.svelte.js';
  import UpdateDialog from './lib/components/UpdateDialog.svelte';
  import SavingDialog from './lib/components/SavingDialog.svelte';
  import DocsPopup from './lib/components/DocsPopup.svelte';
  import ExportProgress from './lib/components/ExportProgress.svelte';
  import ExportCloseTrap from './lib/components/ExportCloseTrap.svelte';
  import { isExportWindowHash } from './lib/replay/exportwindow.js';
  // The export window (exportwindow.js) is a small titled window that shows ONLY
  // the export progress and Cancel: the shell's other content is hidden (the style
  // block below) but stays mounted, so the replay keeps playing and exporting.
  const inExportWindow = typeof location !== 'undefined' && isExportWindowHash(location.hash);
  // The floating background-work indicator's chip — App-level inline
  // markup (no wrapper component): StatusChip is THE progress widget
  // (never a second bar), rendered here in its inline mode.
  import StatusChip from './lib/components/StatusChip.svelte';
  import PlayerProfile from './lib/views/PlayerProfile.svelte';
  import { parseHash, legacyTabRedirect } from './lib/router.js';
  import {
    NAV_ACTIONS,
    MATCH_FAMILY,
    PROFILE_FAMILY,
    MAPS_FAMILY,
    UTILITY_FAMILY,
    expandReplayHash,
    isNavEnabled,
    resolveNavTarget,
  } from './lib/nav.js';
  import { nextReplayAlive, nextDocked, nextMiniStep, miniSizePx, backOrigin } from './lib/keepalive.js';
  import { arbitrate, captureScroll, scrollTopFor } from './lib/viewstate.svelte.js';
  // THE background-work aggregate behind the floating indicator — plain
  // module state read through subscribeWork into the $state below (the
  // services.js store pattern; see the module header for the rules).
  import { subscribeWork, dismissWork } from './lib/workstate.svelte.js';
  import { listMatchesPage, listJobs } from './lib/services.js';
  import { checkLibraryHealth, shouldWarm, bootLibraryReads } from './lib/libraryhealth.js';
  import Degraded from './lib/components/Degraded.svelte';
  import {
    WARM_VIEWS,
    onPlacementsChanged,
    createWarmPacer,
    ensureWarmFrame,
    warmFrameMs,
    runWhenInputIdle,
    trackInput,
  } from './lib/warm.js';
  import * as S from './lib/strings/index.js'; // chrome copy (strings-audit Check B)
  // The ?probe=1 operator readout (frameprobe.js — its entry comment is
  // THE 60-second collection procedure). Same module instance the
  // engine/renderer record into; probeEnabled is the ONE gate.
  import { frameProbe, probeEnabled } from './lib/replay/frameprobe.js';
  import { warmWalkProbe } from './lib/warmwalkprobe.js';
  import { CLOSE_REOPEN_CFG_PATH, closeReopenProbe } from './lib/replay/closereopenprobe.js';
  import { SWITCH_CFG_PATH, switchProbe } from './lib/replay/switchprobe.js';

  // Hand-rolled hash router: the route table (parseHash) lives in
  // lib/router.js with its own tests; this component owns the hashchange
  // wiring and the view switch. The initial parse is a plain const so
  // both seeds below read it once (no state_referenced_locally noise).
  // A legacy Weapons link is rewritten to Aim's Weapons sub-tab first (replace, no history entry).
  const legacyBoot = legacyTabRedirect(location.hash);
  if (legacyBoot) location.replace(legacyBoot);
  const firstRoute = parseHash(location.hash);

  // Boot-warm the Library's first paint — the loading ladder's rung 1
  // (PRODUCT.md "### Defaults": pre-load what the user will plausibly ask
  // for next). This is the earliest hook that knows the FIRST route (main.js
  // mounts App before any view), so when it is the Library the exact reads
  // that view's mount fires start right here: the first match-list window
  // (200 = store.ListMatchesPageSize, the same window Library asks for —
  // carrying the route query's facets, the same seeds Library starts from,
  // so the warm key is the key ITS first fetch builds) and the job list.
  // Both are cachedRead in services.js, so Library's mount awaits these
  // SAME in-flight promises — one IPC round trip, not two — and the cache
  // flushes on every spectra:* data event like the rest. Fire-and-forget:
  // a failure never blocks boot (the view still issues its own reads and
  // surfaces its own errors), and every library-changed / job-* event
  // invalidates before the view refetches, so a warm entry can never be
  // served past a change.
  // The health check runs first (libraryhealth.js): a damaged library boots
  // to the corrupted-library panel instead, with no library read and no warm
  // pass. libraryHealth stays null until the check answers, and the template
  // renders nothing until then, so no view mounts ahead of the answer.
  let libraryHealth = $state(null);
  checkLibraryHealth().then(async (h) => {
    libraryHealth = h;
    bootLibraryReads(h, firstRoute, {
      matches: (q) => listMatchesPage('', 'extracted_at', true, 0, 200, q).catch(() => {}),
      jobs: () => listJobs().catch(() => {}),
    });
    // Required CS2 data screen: MapPackPrompt probes the kinds itself and
    // opens whenever any is missing (every launch). It lives inside the
    // healthy shell, so it is bound only after this flush; a degraded
    // library mounts no prompt and the call is a no-op. It cannot be
    // dismissed and stays open until the read finishes. Never throws,
    // never blocks startup.
    await tick();
    mapPackPrompt?.maybePrompt();
  });

  let route = $state(firstRoute);
  // Replay keep-alive (mini-player dock) — App OWNS the instance record:
  // {id, hash} while a Replay component is mounted (scope + transition in
  // lib/keepalive.js, pure and unit-tested), null when none. The record
  // is updated in the hashchange handler BEFORE `route` flips (one flush),
  // so the mount condition below can never observe an out-of-scope record.
  // It lives in $state only — no persistent store (sessionStorage /
  // localStorage stay forbidden); the one sanctioned module-scoped
  // view-state exception is the process-scoped registry
  // (lib/viewstate.svelte.js) — non-nav state, process-lifetime only.
  let alive = $state(nextReplayAlive(null, firstRoute, location.hash));
  // docked — the record is shown as the mini dock (minimized) rather than
  // hidden (left through a top-level tab). Set by Replay's Minimize
  // (onMinimize), cleared on every replay-route arrival (nextDocked).
  // miniStep — the dock's −/+ size (session-only: App's $state; no pref).
  let docked = $state(false);
  let miniStep = $state(0);
  // In-app origin for views that return "where you came from":
  // PlayerProfile's back button resolves it through profileBackTarget
  // (lib/nav.js). Recorded on every hashchange — the hash BEFORE the
  // current one — so it is empty until the first navigation.
  let originHash = $state('');
  // The Match tab's TARGET memory (L4): the last match-family hash the
  // user visited this SESSION — the FULL path+query, so returning to the
  // tab lands on the exact tab / round / URL filters they left (a stale
  // memory hitting a deleted match lands on Match's own "not found").
  // Session-scoped by ruling: App $state only — no pref, no viewstate
  // registry, no route query (the registry never holds anything that is
  // or should be a link; a link-shaped value belongs in the URL, and this
  // is a "where was I" breadcrumb). Seeded from the boot route and
  // written in the hashchange handler below IN THE SAME FLUSH as
  // `route`/`alive`/`originHash`; lib/nav.js's isNavEnabled/resolveNavTarget
  // read it through the derived ctx, so the rail's disabled states and
  // targets can never diverge from the click.
  let lastMatchHash = $state(MATCH_FAMILY.has(firstRoute.name) ? location.hash : '');
  // The Profiles tab's TARGET memory (N7) — the exact twin of the Match
  // memory above: the last PROFILE_FAMILY hash the user visited this
  // SESSION (the directory OR a player page — the whole family, the
  // last PLACE in the tab), full path+query verbatim, seeded from the
  // boot route and written in the SAME hashchange flush. Same session-
  // breadcrumb ruling: App $state only — no pref, no viewstate registry,
  // no route query. Profiles is a 'fallback' policy (lib/nav.js): always
  // enabled, so an empty memory simply targets the directory.
  let lastProfilesHash = $state(PROFILE_FAMILY.has(firstRoute.name) ? location.hash : '');
  // The Maps tab's TARGET memory: the exact twin of the Profiles memory above, over the Maps
  // family (the map directory or one map's page). Session-scoped, a 'fallback' policy (lib/nav.js).
  let lastMapsHash = $state(MAPS_FAMILY.has(firstRoute.name) ? location.hash : '');
  // The Utility library's TARGET memory: the twin of the Maps memory over the utility family (the
  // last kind tab visited this session). Session-scoped, a 'fallback' policy (lib/nav.js).
  let lastUtilityHash = $state(UTILITY_FAMILY.has(firstRoute.name) ? location.hash : '');
  let lastHash = location.hash;
  let mapPackPrompt = $state(null); // MapPackPrompt instance (bind:this)
  // The required CS2 data screen is up (MapPackPrompt binds it). While it is,
  // the work pill is hidden: the read is foreground work shown on that screen.
  let setupActive = $state(false);
  // The start-up notice of a session that ended during heavy work: asked once
  // here; shown in the CS2 data dialog when that is up, else at the top (above).
  loadCrashNotice();

  // Floating background-work indicator snapshot — TRANSIENT by State
  // placement (busy/error never restore): subscribeWork hands the pill's
  // whole display record (visible/status/progress/stage/error) from the
  // workstate aggregate; the ✕ calls dismissWork (hides the INDICATOR,
  // never the work). Mounted in .shell below every view swap — the pill
  // follows the user across pages.
  let work = $state({ visible: false, error: '', status: 'running', progress: 0, stage: '' });

  // Documentation popup (the user guide) — TRANSIENT by State placement:
  // dialogs never restore, so open/target live only in this $state (no
  // URL, no viewstate registry, no storage). `docsSection` is the target
  // for the NEXT open (null = the guide's top: the Overview tab's first
  // section) and is cleared on close; `docsToken` bumps on every request
  // so asking for the SAME section while already open still re-targets
  // (the popup's scroll effect is value-keyed). The popup resolves a
  // section id to its OWNING TAB itself (registry.findDocBySection), so
  // entry points pass a bare section id. Entry points call openDocs: the
  // sidebar Help button (null), Builder's `?` ('metric-language') and
  // every view-header `?` (HelpButton.svelte — the section each view
  // passes, Match following its active tab).
  let docsOpen = $state(false);
  let docsSection = $state(null);
  let docsToken = $state(0);
  function openDocs(section) {
    docsSection = section ?? null;
    docsToken += 1;
    docsOpen = true;
  }
  function closeDocs() {
    docsOpen = false;
    docsSection = null;
  }

  // Keep-alive activation: true only while the ROUTE is the replay view
  // (the record is non-null only in scope, so route.name alone decides).
  // Deactivating (→ same-id match route) collapses Replay into the dock;
  // activating restores it. Replay reads this as its `active` prop.
  const replayActive = $derived(!!alive && route.name === 'replay');
  // The mini dock: minimized AND on a non-replay route (any view). A
  // record that is neither expanded nor docked is hidden + paused.
  const dockShown = $derived(!!alive && docked && route.name !== 'replay');
  const miniPx = $derived(miniSizePx(miniStep));
  // The query Replay consumes: taken from the CAPTURED replay hash —
  // while active it equals the live route query; while collapsed it stays
  // frozen at the last replay state (filter/scope/loop context), never the
  // match route's query (which would reset the filter to defaults).
  const replayQuery = $derived(alive ? parseHash(alive.hash).query || {} : {});

  // Displaced-view overlay (the "replay on top, nothing beneath is
  // destroyed" rule): while the replay route is expanded, the view the
  // user was on when the dock expanded (?back= — path AND query ride it:
  // backOrigin copies the whole live hash, expandReplayHash stamps it,
  // parseHash re-splits on the first ?) stays MOUNTED beneath the overlay
  // instead of being destroyed by the chain's branch transition.
  //
  // THE INVARIANT THAT MAKES THIS WORK: at expand, `back` IS the hash
  // that was just rendering — parseHash('/' + back) yields the same
  // branch with the same props the live route had one tick ago, so the
  // {#if} chain below never swaps branches and the instance never
  // remounts; at minimize, goBack() navigates to '/' + back — exactly
  // the string parsed here — so the identical parse lands and the
  // displaced instance simply BECOMES the live route view (same branch,
  // same props, still no remount). Off-replay, viewRoute === route (the
  // chain is byte-identical to today); replay WITHOUT ?back (same-id
  // jumps, hand-edited links) → null → the {#if viewRoute} guard renders
  // nothing beneath = today's behavior (minimize then falls back to
  // goBack's /match/:id, which mounts fresh). The degenerate
  // back=replay/… parses to a replay route and hits the chain's replay
  // branch (renders nothing) — by construction, never a special case.
  const displaced = $derived(
    route.name === 'replay' && route.query?.back ? parseHash('/' + route.query.back) : null,
  );
  const viewRoute = $derived(route.name === 'replay' ? displaced : route);

  // .content scroll — per-view position across navigation
  // (viewstate.svelte.js): App owns the scroll container, so the LEAVE
  // capture happens in the hashchange handler below — while the
  // outgoing view is still the rendered one — and the ENTER restore in
  // this effect, after the incoming view's DOM is in. arbitrate() is
  // the pure (prev, route) → next decision: SAME view → keep (the
  // position carries untouched — a match tab hop or a query-only change
  // never re-scrolls, exactly as today), another view → restore ITS
  // stored top (0 the first time), boot → nothing (the browser's own
  // first paint is left alone). The key is view-level (scrollKey in
  // viewstate.svelte.js), so scroll of A never applies to B.
  let contentEl = $state(null);
  // {key, top} of the view being left. Deliberately non-reactive: it is
  // written only in the hashchange handler, always together with
  // `route = next`, so the effect below re-runs on every navigation
  // anyway (same one-flush discipline as the keep-alive record above).
  let scrollRec = null;
  // The match kept mounted across navigation (see the app-views block below).
  let keptMatch = $state(null);
  $effect(() => {
    if (viewRoute && viewRoute.name === 'match' && viewRoute.id != null) keptMatch = viewRoute.id;
  });
  // The player profile kept mounted the same way: its steam id and query are
  // remembered from the last player route, so the hidden instance keeps its props.
  let keptPlayer = $state(null);
  $effect(() => {
    if (viewRoute && viewRoute.name === 'player') {
      keptPlayer = { steamId: viewRoute.steamId, query: viewRoute.query || {} };
    }
  });
  // The map page kept mounted the same way (the Maps pillar's twin of keptPlayer): its map id is
  // remembered from the last map route, so the hidden instance keeps its prop.
  let keptMap = $state(null);
  $effect(() => {
    if (viewRoute && viewRoute.name === 'map') keptMap = { mapName: viewRoute.mapName };
  });
  // Pre-warming (lib/warm.js): the view panes mount one per step. The match and
  // profile are no longer pre-warmed; the first click on each builds its own.
  let warmStep = $state(0); // how many WARM_VIEWS panes have mounted
  let warmPlacements = $state(0); // bumped on every "use as my view" change
  $effect(() => onPlacementsChanged(() => (warmPlacements += 1)));
  // The walk (lib/warm.js): one view mounts per paced gap, until every pane is
  // mounted. The gap after a mount is max(floor in frames, share * the mount's
  // measured cost), so a heavy view waits longer and a light one does not wait for
  // a fixed step. The walk starts once the library health answers, after the frame
  // sample; a pending click or key defers the next mount (runWhenInputIdle).
  const warmPacer = createWarmPacer();
  let warmAlive = true;
  let warmStarted = false;
  let warmTimer = 0;
  function scheduleWarmMount() {
    warmPacer.setFrameMs(warmFrameMs());
    const delayMs = warmPacer.nextDelay();
    warmTimer = setTimeout(() => {
      warmTimer = 0;
      runWhenInputIdle(() => mountWarmView(delayMs));
    }, delayMs);
  }
  // mountWarmView times the warm write itself: the pane's mount runs inside
  // flushSync, so mountMs is the cost of this write, not the walk's wait.
  function mountWarmView(delayMs) {
    if (!warmAlive) return;
    const t0 = performance.now();
    warmStep += 1;
    flushSync();
    const mountMs = performance.now() - t0;
    warmPacer.recordMount(mountMs);
    warmWalkProbe.step(warmStep, WARM_VIEWS, { delayMs, mountMs, frameMs: warmPacer.frameMs });
    if (warmStep < WARM_VIEWS.length) scheduleWarmMount();
  }
  onDestroy(() => {
    warmAlive = false;
    clearTimeout(warmTimer);
  });
  $effect(() => {
    if (!shouldWarm(libraryHealth) || warmStarted) return;
    warmStarted = true;
    trackInput();
    ensureWarmFrame().then(() => {
      if (warmAlive) scheduleWarmMount();
    });
  });
  // The walk's measurement (warmwalkprobe.js; a no-op without ?probe=1): the walk
  // starts its record here, and each mount closes its step with the measured cost.
  $effect(() => {
    warmWalkProbe.step(0, WARM_VIEWS);
  });
  $effect(() => {
    const r = viewRoute;
    const content = contentEl;
    if (!content || !scrollRec) return; // boot: no view has been left yet
    const next = arbitrate(scrollRec, r);
    if (!next || next.keep) return;
    content.scrollTop = scrollTopFor(next.key);
  });

  // expandReplay — THE expand path of the dock (both triggers go through
  // it: the mini-panel's click below, and Match's header "Watch replay"
  // via the expandReplay prop — see Match.svelte). One navigation:
  // the captured replay hash with ?back= rewritten to the LATEST match
  // path (keepalive.backOrigin), so the return trip out of the expanded
  // replay (the Minimize cell, and Close before its teardown) lands on
  // the tab the user was actually on. Never replayHash() here: that is
  // the FRESH-entry builder and would reset the live query state.
  function expandReplay() {
    if (!alive || route.name === 'replay') return; // no instance / already expanded
    nav(expandReplayHash(alive.hash, backOrigin(location.hash)));
  }

  // The header-button flavor: null while no same-id instance is alive
  // (Match then falls back to its fresh-entry replayHash exactly as today).
  const matchExpand = $derived(
    alive && alive.id === route.id && route.name === 'match' ? expandReplay : null,
  );

  // Keyboard activation of the collapsed dock (Enter/Space — input.js's
  // window keys are inert while inactive, so Space cannot double-fire).
  function onDockKey(e) {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      expandReplay();
    }
  }

  // closeReplay — THE teardown path, shared by BOTH Close affordances:
  // the dock panel's X (rendered only while collapsed) and Replay's
  // topbar Close cell — which receives this exact handler as its
  // onClose prop (that cell exits to the back origin via goBack FIRST,
  // then lands here; never forked). Destroy the kept-alive instance:
  // `alive = null` unmounts the whole {#if alive} wrapper, so Replay's
  // own cleanup runs exactly as it does
  // for any out-of-scope route — the component and its engine/renderer
  // memory are gone — and the user stays on whatever match route they are
  // on. The next replay navigation then mounts FRESH (the header's
  // "Watch replay" falls back to replayHash as if no instance ever
  // existed).
  // stopPropagation FIRST: the whole wrapper is the expand target (its
  // click handler and onDockKey ride the div), so this click must never
  // bubble into expandReplay — and the paired onDockCloseKey below stops
  // the Enter/Space keydown that activates the focused BUTTON, whose own
  // default click then lands here (close, never expand).
  function closeReplay(e) {
    e.stopPropagation();
    alive = null;
    docked = false;
  }

  // onMinimize — Replay's Minimize calls this BEFORE its navigation back
  // to the origin (lib/keepalive.js nextDocked): the instance docks and
  // follows the user across views instead of hiding.
  function onMinimize() {
    docked = true;
  }

  function resizeMini(delta) {
    miniStep = nextMiniStep(miniStep, delta);
  }

  function onDockCloseKey(e) {
    e.stopPropagation(); // no preventDefault: the button's own click should still fire
  }

  // Focus management for the displaced-view overlay — Dialog.svelte's
  // restoreTo pattern: expanding captures document.activeElement and
  // moves focus ONTO the overlay container (tabindex -1 while expanded —
  // the wrapper's dynamic tabindex below), so a keyboard user lands on
  // the replay; minimize/close hands focus back — ONLY when the captured
  // element survived the trip (still connected — a preserved view's
  // button does, an unmounted one doesn't) AND focus was not deliberately
  // moved elsewhere (still on/inside the overlay, or dropped to body by
  // its teardown; a sidebar click meanwhile is respected — the sidebar is
  // interactive BY DESIGN while the overlay covers only the content
  // area). preventScroll on both legs: neither the move nor the restore
  // may scroll the preserved .content underneath. No focus trap beyond
  // that — the overlay is a landing point, not a modal.
  let keepAliveEl = $state(null); // the .rp-keepalive wrapper (the overlay container)

  $effect(() => {
    if (!replayActive) return;
    const overlay = keepAliveEl;
    const prev = document.activeElement;
    overlay?.focus({ preventScroll: true });
    return () => {
      const active = document.activeElement;
      const focusStillOnOverlay =
        !active ||
        active === document.body ||
        active === document.documentElement ||
        active === overlay ||
        !!overlay?.contains(active);
      if (
        focusStillOnOverlay &&
        prev &&
        prev !== document.body &&
        prev !== document.documentElement &&
        prev !== active &&
        prev.isConnected &&
        typeof prev.focus === 'function'
      ) {
        prev.focus({ preventScroll: true });
      }
    };
  });

  // Sidebar layout partitions the shared action list (lib/nav.js):
  // `bottom` entries (Settings) pin to the rail's foot as a gear; every
  // other action renders in the main icon list. Membership itself stays
  // in NAV_ACTIONS, the one list.
  // Power-user tabs fold under a code button above Help (owner request).
  // Their NAV_ACTIONS entries stay in the shared list (route
  // highlight); the rail renders them in the folder, in this fixed order.
  // Rendered top-down, so the pipeline reads BOTTOM-UP: SQL console →
  // Analysis primitives (Zones → Analysis rules) → Metric builder →
  // Component builder → Reports builder.
  const POWER_USER_LABELS = ['Reports builder', 'Component builder', 'Metric builder', 'Analysis primitives', 'SQL console'];
  const mainActions = NAV_ACTIONS.filter((a) => !a.bottom && !POWER_USER_LABELS.includes(a.label));
  const bottomActions = NAV_ACTIONS.filter((a) => a.bottom);
  const powerActions = POWER_USER_LABELS.map((l) => NAV_ACTIONS.find((a) => a.label === l));
  // Folder state: in-memory only (default collapsed). The rail persists
  // no UI state, and App's view state forbids localStorage.
  let powerOpen = $state(false);
  // The folder shows the active treatment while a folded route is the
  // current view, collapsed or not (the same nav.active(route) decision
  // the entries use), so the view stays visible with the folder shut.
  const powerActive = $derived(powerActions.some((a) => a.active(route)));
  // The ctx every nav click resolves through (lib/nav.js
  // isNavEnabled/resolveNavTarget): derived so the rail's disabled
  // states, tooltips and targets re-evaluate the moment the memory flips
  // — one object for the rail.
  const navCtx = $derived({ lastMatchHash, lastProfilesHash, lastMapsHash, lastUtilityHash });

  // Frame-probe HUD — the ?probe=1 operator readout (App-level so it
  // shows over whatever view is active; procedure in frameprobe.js).
  // probeLatched is THE latch: the boot route (firstRoute) or ANY later
  // navigation whose parsed query carries ?probe=1 turns it on for the
  // session — nav.js rebuilds queries on navigation, so a derived-only
  // gate would drop the key (and the strip) exactly when the operator
  // starts measuring. It can never appear WITHOUT the param. The 1 s
  // tick reads the probe's own line() (no percentile logic here, no
  // per-frame DOM writes) and honors the runtime console toggle
  // __spectraFrameProbe.showHud; while the param was never seen there
  // is no timer and no DOM at all.
  let probeLatched = $state(probeEnabled(firstRoute.query));
  // The report sink (probereport.js) arms with the latch: frameProbe.armed.
  frameProbe.armed = probeEnabled(firstRoute.query);
  let probeHud = $state(false);
  let probeLine = $state('');
  // The suspect-marks line (frameprobe marksLine) — the strip's second
  // line; '' hides it (showMarks = false).
  let probeMarks = $state('');
  $effect(() => {
    if (probeEnabled(route.query)) {
      probeLatched = true;
      frameProbe.armed = true;
    }
  });
  // Dev-only probe navigation (SPECTRA_PROBE_NAV → GET /api/probe/nav, see
  // src/probesink.go): a probe session started on the library route gets
  // the named hash applied through the router 2 s after boot, so scripted
  // runs exercise the in-app navigation path (make probe-run NAV=1). Absent
  // the env the endpoint answers "" and nothing navigates.
  if (probeEnabled(firstRoute.query)) {
    setTimeout(() => {
      fetch('/api/probe/nav')
        .then((r) => (r.ok ? r.json() : null))
        .then((c) => {
          const h = c && typeof c.hash === 'string' ? c.hash : '';
          if (h.length > 1 && h[0] === '#') location.hash = h;
        })
        .catch(() => {});
    }, 2000);
  }
  // Dev-only close-and-reopen schedule (SPECTRA_PROBE_CLOSE_REOPEN → GET
  // /api/probe/cycle, closereopenprobe.js): armed here, started by the first
  // replay's play start. Absent the env the endpoint answers zeros: no-op.
  if (probeEnabled(firstRoute.query)) {
    fetch(CLOSE_REOPEN_CFG_PATH)
      .then((r) => (r.ok ? r.json() : null))
      .then((c) =>
        closeReopenProbe.arm(c, {
          // The topbar Close's own sequence (Replay.closeInstance): leave the
          // replay route, then the closeReplay teardown.
          close: () => {
            location.hash = '#/';
            closeReplay({ stopPropagation() {} });
          },
        }),
      )
      .catch(() => {});
  }
  // Dev-only top-level switch sequence (SPECTRA_PROBE_SWITCH → GET
  // /api/probe/switch, switchprobe.js): library → match → library → match, with
  // a frame window per switch and one report at the end (make probe-run
  // SWITCH=1 MATCH=<id>). Absent the env the endpoint answers "": no-op.
  if (probeEnabled(firstRoute.query)) {
    fetch(SWITCH_CFG_PATH)
      .then((r) => (r.ok ? r.json() : null))
      .then((c) => switchProbe.arm(c))
      .catch(() => {});
  }
  $effect(() => {
    if (!probeLatched) return; // no ?probe=1 → zero cost, no strip
    probeHud = frameProbe.showHud !== false;
    probeLine = frameProbe.line();
    probeMarks = frameProbe.showMarks !== false ? frameProbe.marksLine() : '';
    const id = setInterval(() => {
      probeLine = frameProbe.line();
      probeMarks = frameProbe.showMarks !== false ? frameProbe.marksLine() : '';
      probeHud = frameProbe.showHud !== false;
    }, 1000);
    return () => clearInterval(id);
  });

  onMount(() => {
    const onChange = () => {
      // A legacy Weapons link: replace the hash with Aim's Weapons sub-tab (no history entry); the
      // replaced hash fires its own hashchange, which routes it.
      const legacy = legacyTabRedirect(location.hash);
      if (legacy) {
        location.replace(legacy);
        return;
      }
      originHash = lastHash;
      lastHash = location.hash;
      const next = parseHash(location.hash);
      // Scroll capture FIRST — viewRoute still reads the outgoing view
      // (route has not flipped yet), and .content still holds its
      // position: record it under the outgoing view's key so the effect
      // above can restore the INCOMING view's own position after the
      // chain re-renders (one flush, same discipline as `alive` below).
      scrollRec = captureScroll(viewRoute, contentEl ? contentEl.scrollTop : 0);
      // Keep-alive FIRST (same flush as `route` below): replay routes
      // create/refresh the captured hash, same-id match routes keep the
      // record (hash frozen), everything else drops it → unmount.
      alive = nextReplayAlive(alive, next, location.hash);
      docked = nextDocked(docked, next);
      // The Match tab's target memory — SAME flush as `route` (it is the
      // "where I was" twin of the highlight the flip below re-renders):
      // any match-family route overwrites it with the FULL live hash
      // (path + query), every other route leaves it alone so the tab
      // keeps its way back. lib/nav.js isNavEnabled gates what the stored
      // value must still parse to; storing needs only the family.
      if (MATCH_FAMILY.has(next.name)) lastMatchHash = location.hash;
      // The Profiles twin (N7): same flush, same rule — a profile-family
      // route (directory or player page) overwrites its memory with the
      // FULL live hash, everything else leaves it alone so the tab keeps
      // its way back. lib/nav.js validates what the stored value must
      // still parse to; storing needs only the family.
      if (PROFILE_FAMILY.has(next.name)) lastProfilesHash = location.hash;
      // The Maps twin: same flush, same rule, over the Maps family.
      if (MAPS_FAMILY.has(next.name)) lastMapsHash = location.hash;
      // The Utility library twin: same flush, same rule, over the utility family.
      if (UTILITY_FAMILY.has(next.name)) lastUtilityHash = location.hash;
      route = next;
    };
    window.addEventListener('hashchange', onChange);

    // Report the window size to Go (debounced) whenever the user resizes,
    // so the next launch can restore it. See prefs.go on the Go side.
    let timer;
    const report = () => {
      clearTimeout(timer);
      timer = setTimeout(() => {
        AppService.SaveWindowSize(window.innerWidth, window.innerHeight).catch(
          console.error,
        );
      }, 500);
    };
    window.addEventListener('resize', report);

    // Sound bank warm-up (lib/replay/soundbank.js): decode the sound manifest
    // in idle time after the first paint, so replays open with their buffers
    // ready. An empty manifest is a no-op. When an extraction ends, drop the
    // bank (a re-extraction can rewrite files under the same URL) and re-warm
    // from the reset manifest memo.
    const warmAfterPaint = () => setTimeout(scheduleSoundWarm, 0);
    if (typeof requestAnimationFrame === 'function') requestAnimationFrame(warmAfterPaint);
    else warmAfterPaint();
    // An extraction rewrites the radar tiles behind the same URLs. The tile cache is
    // module-level, so it is dropped here (always mounted), not only by a zones view.
    const offAssets = onAssetsChanged(() => {
      resetSoundBank();
      scheduleSoundWarm();
      invalidateTiles();
    });

    return () => {
      clearTimeout(timer);
      offAssets();
      window.removeEventListener('hashchange', onChange);
      window.removeEventListener('resize', report);
    };
  });

  // The workstate subscription — the store pattern: register once (no
  // reactive deps → runs once after mount), copy every snapshot into the
  // $state above, unsubscribe on destroy.
  $effect(() => {
    const off = subscribeWork((snap) => {
      work = snap;
    });
    return off;
  });

  function nav(hash) {
    location.hash = hash;
  }
</script>

<div class="shell" class:export-window={inExportWindow}>
  {#if libraryHealth === null}
    <!-- the health check has not answered: nothing mounts ahead of it -->
  {:else if !libraryHealth.ok}
    <Degraded health={libraryHealth} />
  {:else}
  <nav class="sidebar" aria-label={S.common.appSidebarLabel}>
    <!-- One action list (lib/nav.js NAV_ACTIONS) — membership, order, labels and icons
         live there; active(route) drives the highlight here and
         isNavEnabled/resolveNavTarget (through navCtx) drive the
         disabled state, its tooltip and the click's target. The button
         is icon-only: the label rides title/aria-label (hover tooltip),
         swapped for the why-tooltip while disabled. -->
    {#each mainActions as a (a.label)}
      <!-- Disabled actions (the Match tab before a match has been opened
           this session): lib/nav.js isNavEnabled/resolveNavTarget are the
           ONE decision — the rail disables the button and explains why in
           the tooltip. -->
      {@const enabled = isNavEnabled(a, navCtx)}
      <button
        class="nav-item"
        class:active={a.active(route)}
        type="button"
        title={enabled ? a.label : S.common.navMatchDisabled}
        aria-label={a.label}
        aria-current={a.active(route) ? 'page' : undefined}
        disabled={!enabled}
        onclick={() => nav(resolveNavTarget(a, navCtx))}
      >
        <span class="codicon {a.icon}" aria-hidden="true"></span>
      </button>
    {/each}
    <div class="spacer"></div>
    <!-- Power-user folder (owner request): the code button toggles the
         four builder/console entries above it. The toggle is always the
         LAST item of the group, so when expanded the entries stack above
         it. Same entries, same isNavEnabled/resolveNavTarget/active(route)
         path as the main loop. Expanded, the whole folder wears a faint
         outline. -->
    <div class="rail-folder" class:rail-folder-open={powerOpen}>
      {#if powerOpen}
        {#each powerActions as a (a.label)}
          {@const enabled = isNavEnabled(a, navCtx)}
          <button
            class="nav-item"
            class:active={a.active(route)}
            type="button"
            title={enabled ? a.label : S.common.navMatchDisabled}
            aria-label={a.label}
            aria-current={a.active(route) ? 'page' : undefined}
            disabled={!enabled}
            onclick={() => nav(resolveNavTarget(a, navCtx))}
          >
            <span class="codicon {a.icon}" aria-hidden="true"></span>
          </button>
        {/each}
      {/if}
      <button
        class="nav-item"
        class:active={powerActive}
        type="button"
        title={S.common.appPowerLabel}
        aria-label={S.common.appPowerLabel}
        aria-expanded={powerOpen}
        onclick={() => (powerOpen = !powerOpen)}
      >
        <span class="codicon codicon-code" aria-hidden="true"></span>
      </button>
    </div>
    <!-- Help — opens the docs popup; NOT a route, so it never takes the
         nav's active treatment and is never "the current view" (no
         class:active, no aria-current, no nav() call, no hash change).
         It is a button that wears the nav chrome, deliberately NOT in
         NAV_ACTIONS — that list is navigations (hash + active(route)),
         and overlay openers are actions. -->
    <button
      class="nav-item"
      type="button"
      title="Help"
      aria-label={S.common.appHelpLabel}
      aria-haspopup="dialog"
      aria-expanded={docsOpen}
      onclick={() => openDocs(null)}
    >
      <span class="codicon codicon-question" aria-hidden="true"></span>
    </button>
    <!-- Pinned bottom entries (Settings) — same list, split by the
         `bottom` flag; see mainActions above. -->
    {#each bottomActions as a (a.label)}
      {@const enabled = isNavEnabled(a, navCtx)}
      <button
        class="nav-item"
        class:active={a.active(route)}
        type="button"
        title={enabled ? a.label : S.common.navMatchDisabled}
        aria-label={a.label}
        aria-current={a.active(route) ? 'page' : undefined}
        disabled={!enabled}
        onclick={() => nav(resolveNavTarget(a, navCtx))}
      >
        <span class="codicon {a.icon}" aria-hidden="true"></span>
      </button>
    {/each}
  </nav>
  <main class="content" bind:this={contentEl}>
    {#if crashNotice.show && !setupActive}<CrashNotice />{/if}
    <!-- Replay keep-alive (mini-player dock): rendered OUTSIDE the view
         chain so it can coexist with the match view. The wrapper has
         three states: display:contents while active (the layout is
         byte-for-byte the pre-keep-alive one — .replay-view stays
         .content's direct child); a FIXED OVERLAY over the content area
         while active AND expanded over a preserved view (.rp-keepalive-cover
         — the displaced-view overlay, see viewRoute above; the preserved
         view stays mounted + inert beneath it); and a fixed bottom-right
         panel while collapsed (its own .rp-keepalive CSS in style.css;
         dialogs at z-60 stay above it). The WHOLE collapsed panel is the
         expand target (role=button + click/key) — expandReplay above is
         the one path. {#key alive.id} keeps the old {#key route.id}
         remount rule: same id → never remount (query changes ride the
         replayQuery prop); a different id destroys the instance and
         fresh-loads; alive → null unmounts it (cleanup runs as before). -->
    {#if alive}
      <!-- svelte-ignore a11y_no_noninteractive_tabindex (both ends are
           DYNAMIC through ternaries the compiler cannot pair up: while
           docked this element is the dock's role=button with
           tabindex 0; while expanded it is the overlay container with
           tabindex -1 and NO role — the focus target the $effect above
           lands on. The ignore covers the expanded, role-less case.) -->
      <div
        class="rp-keepalive"
        class:rp-keepalive-cover={replayActive}
        class:rp-keepalive-mini={dockShown}
        class:rp-keepalive-hidden={!replayActive && !dockShown}
        style="--rp-mini-w: {miniPx.w}px; --rp-mini-h: {miniPx.h}px"
        bind:this={keepAliveEl}
        role={dockShown ? 'button' : undefined}
        tabindex={replayActive ? -1 : dockShown ? 0 : undefined}
        aria-label={dockShown ? S.common.appExpandReplayLabel : undefined}
        title={dockShown ? S.common.appExpandReplayLabel : undefined}
        onclick={dockShown ? expandReplay : null}
        onkeydown={dockShown ? onDockKey : null}
      >
        {#key alive.id}
          <Replay
            id={alive.id}
            query={replayQuery}
            active={replayActive}
            {nav}
            {openDocs}
            onClose={closeReplay}
            {onMinimize}
            miniStep={miniStep}
            onMiniResize={resizeMini}
          />
        {/key}
        {#if dockShown}
          <!-- Close (X): the panel's TOP-RIGHT corner, collapsed state
               ONLY — the full replay view's single way out is its Back
               button, so this can never appear there. It sits inside
               the expand target above, hence the stopPropagation pair
               (closeReplay / onDockCloseKey): a click or Enter/Space on
               the X closes the instance and NEVER also expands it. -->
          <button
            type="button"
            class="btn rp-keepalive-close"
            aria-label={S.common.appCloseReplayLabel}
            title={S.common.appCloseReplayTitle}
            onclick={closeReplay}
            onkeydown={onDockCloseKey}
          >
            <span class="codicon codicon-close" aria-hidden="true"></span>
          </button>
        {/if}
      </div>
    {/if}
    <!-- The view chain's HOST: a plain block (layout-neutral — verified
         against style.css: there are NO `.content >` direct-child or
         :first-child/:last-child selectors, and .view's centering is
         width-based, so a full-width wrapper between .content and the
         views changes nothing), holding the chain so the expanded replay
         can keep the displaced view MOUNTED beneath its overlay and
         INERT (viewRoute/inert above — the property is what both WebView
         targets reflect; the sidebar is OUTSIDE .content, hence outside
         this host, hence interactive by design). inert flips with
         replayActive: the overlay is up ⟺ nothing beneath is reachable. -->
    <div class="app-views" inert={replayActive}>
      <!-- The last match viewed stays mounted (hidden while another route is
           shown), so leaving and returning keeps its loaded panels and the
           scroll position the scroll record restores. Only one match is kept:
           a different match id replaces it. -->
      {#key warmPlacements}
      {#if keptMatch > 0}
        {@const onMatch = viewRoute && viewRoute.name === 'match' && viewRoute.id === keptMatch}
        <!-- Off the match route the wrapper keeps its layout (warm-hidden: visibility hidden,
             out of flow, pointer-events none), not display none: a display toggle would take
             every chart and box in the match to zero size and back on each switch, and each
             one re-renders. inert + aria-hidden keep its controls out of focus and the a11y tree. -->
        <div
          class="kept-match"
          class:warm-hidden={!onMatch}
          inert={!onMatch}
          aria-hidden={onMatch ? undefined : 'true'}
          style:display={onMatch ? 'contents' : null}
        >
          <Match id={keptMatch} routeTab={onMatch ? viewRoute.tab || '' : ''} routeSub={onMatch ? viewRoute.sub || '' : ''} routeRound={onMatch && viewRoute.query ? viewRoute.query.round ?? null : null} routeKinds={onMatch && viewRoute.query ? viewRoute.query.kinds ?? null : null} {nav} {openDocs} expandReplay={matchExpand} />
        </div>
      {/if}
      {#if keptPlayer != null && keptPlayer.steamId}
        {@const onPlayer = viewRoute && viewRoute.name === 'player'}
        <div class="kept-player" style:display={onPlayer ? 'contents' : 'none'}>
          <PlayerProfile steamId={keptPlayer.steamId} query={keptPlayer.query} origin={originHash} {nav} />
        </div>
      {/if}
      {#if keptMap != null && keptMap.mapName}
        {@const onMap = viewRoute && viewRoute.name === 'map'}
        <div class="kept-map" style:display={onMap ? 'contents' : 'none'}>
          <MapView mapName={keptMap.mapName} {nav} />
        </div>
      {/if}
      {/key}
      <!-- Warm panes (lib/warm.js): every view in WARM_VIEWS is mounted
           hidden once its step comes, and the current route's pane is shown. -->
      {#each WARM_VIEWS as name, i (name)}
        {#if i < warmStep || (viewRoute && viewRoute.name === name)}
          {@const current = !!viewRoute && viewRoute.name === name}
          <div class="warm-pane" class:warm-hidden={!current} style:display={current ? 'contents' : null}>
            {#if name === 'library'}
              <Library {nav} {openDocs} query={current ? viewRoute.query || {} : {}} />
            {:else if name === 'profiles'}
              <Profiles {nav} {openDocs} />
            {:else if name === 'maps'}
              <Maps {nav} {openDocs} />
            {:else if name === 'utilitylibrary'}
              <UtilityLibrary {nav} {openDocs} query={current ? viewRoute.query : null} />
            {:else if name === 'settings'}
              <Settings {openDocs} />
            {:else if name === 'sql'}
              <SqlConsole {nav} {openDocs} />
            {:else if name === 'builder'}
              <Builder {nav} {openDocs} />
            {:else if name === 'reportbuilder'}
              <ReportsBuilder {openDocs} />
            {:else if name === 'componentbuilder'}
              <ComponentBuilder {nav} {openDocs} />
            {:else if name === 'zones'}
              <AnalysisPrimitives {nav} {openDocs} query={current ? viewRoute.query || {} : {}} />
            {/if}
          </div>
        {/if}
      {/each}
      {#if viewRoute}
        {#if viewRoute.name === 'match'}
          <!-- Rendered by the kept-match block above. -->
        {:else if viewRoute.name === 'player'}
          <!-- Rendered by the kept-player block above. -->
        {:else if viewRoute.name === 'replay'}
          <!-- Replay renders ABOVE (the keep-alive block), outside this
               chain: it must survive into same-id match routes as the
               mini-player dock. Mount/destroy is keyed by the alive record
               (id), so a replay → replay jump for another id remounts it and
               any out-of-scope route destroys it — the same rules the old
               in-chain {#key route.id} gave, plus the cross-route keep-alive.
               This branch ALSO catches the degenerate hand-edited
               back=replay/… (viewRoute = the parsed back → replay): renders
               nothing beneath the overlay, exactly like a replay route with
               no back. -->
        {/if}
      {/if}
    </div>
  </main>
  <MapPackPrompt bind:this={mapPackPrompt} bind:active={setupActive} />
  {/if}
  <!-- The in-app update dialog: held back while the required CS2 data screen is up. -->
  <UpdateDialog blocked={setupActive} />
  <!-- The shutdown "Saving" dialog: transient (open only while the quit
       gate's spectra:saving / spectra:saving-error events say so), mounted
       beside the other App-level overlays. -->
  <SavingDialog />
  <!-- The help side-sheet — transient overlay state (see openDocs
       above), mounted beside the other App-level overlays. -->
  <DocsPopup open={docsOpen} section={docsSection} token={docsToken} onClose={closeDocs} />
  <!-- The export window's progress panel (lib/replay/exportjob.js). The main window
       shows no export progress; it only holds its close trap while an export runs
       (ExportCloseTrap). In the export window the panel is the only visible content
       (see the style block). -->
  {#if inExportWindow}
    <ExportProgress />
  {:else}
    <ExportCloseTrap />
  {/if}
  <!-- Floating background-work indicator (the owner's 2026-11-17 item 1):
       ONE aggregated pill at .shell level, so it follows the user across
       every view swap. Inline App markup + lib/workstate.svelte.js — no
       wrapper component. StatusChip in its INLINE mode is THE progress
       widget (chip + its bar — never a second bespoke bar): determinate
       when a single jobs/metrics entry is the only live source, the
       indeterminate bar otherwise; a held failure swaps it for the failed
       chip + the message (never hidden — the ✕ dismisses). The ✕ hides
       the INDICATOR only, never the work. Transient state (never
       restored). The pill's bar is per phase: its stage names the phase on
       the left (stageLeft), and the bar fills once per phase. z-index/offsets live in style.css (.wk-pill) — the
       ladder there: cover 40 < pill 45 < probe HUD 50 < dialogs 60. -->
  {#if work.visible && !setupActive}
    <div class="wk-pill">
      {#if work.error}
        <StatusChip status="failed" />
        <span class="wk-error" role="alert" title={work.error}>{work.error}</span>
      {:else}
        <StatusChip status={work.status} progress={work.progress} stage={work.stage} stageLeft />
        <span class="wk-label">{S.common.workIndicatorLabel}</span>
        {#if work.hold > 0}
          <!-- The free-memory addendum (owner 2026-12-07): shown ONLY
               while the gate is actually holding a job back — Go's hold
               count, which a job merely queued for its turn never raises.
               .note-amber is THE warning-note spelling (no new class),
               riding its own line inside the pill (.wk-pill wraps). -->
          <span class="note-amber" title={S.common.workIndicatorHoldTitle}
            >{S.common.workIndicatorHoldNote}</span
          >
        {/if}
      {/if}
      <button
        type="button"
        class="btn small wk-dismiss"
        aria-label={S.common.workIndicatorDismissLabel}
        title={S.common.workIndicatorDismissTitle}
        onclick={dismissWork}
      >
        <span class="codicon codicon-close" aria-hidden="true"></span>
      </button>
    </div>
  {/if}
  <!-- Frame-probe HUD — the ?probe=1 operator readout (frameprobe.js;
       gated by probeLatched above — it renders ONLY with the param).
       Diagnostics, not product UI: aria-hidden, pointer-events: none
       (it can never intercept a click — the topbar's rail toggle
       beneath stays fully usable), and z-index 50 = above every content
       layer (30/40), below the modal backdrop (.dlg-back 60). The text
       is frameProbe.line() from the 1 s effect — never per-frame. -->
  {#if probeHud}
    <div class="probe-hud mono" aria-hidden="true">{probeLine}{#if probeMarks}<br>{probeMarks}{/if}</div>
  {/if}
</div>

<style>
  /* The export window: hide everything of the shell except the progress panel.
     visibility (not display) keeps the replay's layout and canvases running. */
  :global(.shell.export-window > *:not(.export-job)) {
    visibility: hidden;
  }
  :global(.shell.export-window > .export-job) {
    position: fixed;
    inset: 0;
    right: auto;
    bottom: auto;
    max-width: none;
    height: 100%;
    flex-direction: column;
    justify-content: center;
    border-radius: 0;
    box-shadow: none;
    box-sizing: border-box;
    padding: 12px 16px;
    text-align: center;
  }
</style>
