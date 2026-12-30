<script>
  import { untrack } from 'svelte';
  import { progressive } from '../progressive.js';
  import { whileCurrent } from '../current.js';
  import LoadBox from '../components/LoadBox.svelte';
  import * as S from '../strings/index.js';
  import { replayHash } from '../nav.js';
  import { contentNoticeText } from '../content.js';
  import { listedPlayers } from '../players.js';
  import { getMatch, getScoreboard, getRounds, getWarnings, getContentNotices, getRoundClasses, getClutches, getKillTags, getVoicePresence, getMatchSummary, subscribeJobProgress, errText } from '../services.js';
  import { fmtDuration, fmtInt, fmtPatch } from '../fmt.js';
  import { teamNames, teamClass } from '../teams.js';
  import { MATCH_TAB_SECTIONS, matchTabSlug } from '../router.js';
  import ComponentFrame from '../components/ComponentFrame.svelte';
  import SurfaceView from '../components/SurfaceView.svelte';
  // The tab bar and the tab set are one builtin component:
  // Match.svelte keeps the header, the warnings and the tab state; the tabs
  // and their content are MatchTabs.
  import MatchTabs from '../builtins/match/MatchTabs.svelte';
  import StatusChip from '../components/StatusChip.svelte';
  import SortTh from '../components/SortTh.svelte';
  import StatCard from '../components/StatCard.svelte';
  import HelpButton from '../components/HelpButton.svelte';
  import { mapIconURL } from '../replay/icons.js';
  import { mapPath } from '../maps.js';
  import { liveIconManifest } from '../iconmanifest.svelte.js';
  // Tier 1 of the loading ladder (PRODUCT.md "### Defaults"): the
  // replay's data bundle, warmed in the BACKGROUND from this screen.
  import { preloadReplay } from '../replay/preload.js';
  import PendingDot from '../components/PendingDot.svelte';
  import { bumpResizeProbe } from '../resizeprobe.js';

  // routeTab: the deep-linked tab from App's route (#/match/:id/<slug> —
  // every tab is deep-linkable, see MATCH_TABS in lib/router.js); '' for
  // plain #/match/:id. Tabs are otherwise local state like every other
  // match tab — see selectTab for how the active tab mirrors itself in
  // the URL.
  // expandReplay: when App still holds a LIVE Replay instance for this
  // match (the mini-player dock — keepalive.js), it is THE expand path
  // back into it (App.expandReplay): "Watch replay" then returns to the
  // running instance (filter/loop/selection/playhead intact) instead of
  // minting a fresh entry hash. Null while no instance is alive → the
  // fresh-entry replayHash below, exactly as before.
  // routeSub: the sub-tab the URL names for the active tab (#/match/:id/<tab>/<sub>); '' for none.
  // routeRound: the round the URL asks open on the Rounds tab (?round=N, from the economy and compare links).
  // routeKinds: the grenade types the Utility throw log shows (?kinds=he,molotov), from a chart's bar.
  let { id = 0, nav = () => {}, routeTab = '', routeSub = '', routeRound = null, routeKinds = null, expandReplay = null, openDocs = () => {} } = $props();

  // The tab set and its panels read through this context (ruling 34): the
  // match, and nothing else. The tab set reads its own data from it, so the
  // view passes nothing else but the active tab and its select.
  const panelContext = $derived({ matchId: id });
  const tabsProps = $derived({
    tab,
    ontab: selectTab,
    // The sub-tab is scoped to the route's tab the same way the round params
    // below are: a tab click sets `tab` synchronously while routeSub updates
    // only when the async hashchange lands, so one flush per click shows the
    // NEW tab with the OLD tab's sub. Ungated, that stale sub was recorded as
    // the incoming tab's pick — `rounds` is the one id shared by Rounds and
    // Economy, so switching between them reset each to the other's sub.
    sub: routeTab === tab ? routeSub : '',
    // The route's ?round=N names ONE surface — the tab its path carries (the
    // router attaches any query to any route, so the scoping is here): the
    // Rounds tab's round detail, or the Economy tab's gear expansion, never
    // both. Scoped by the ROUTE's tab (not the local tab state), so a tab
    // click's one-flush window before the hashchange can never hand the old
    // route's round to the panel it is switching to — that window is how the
    // two tables used to seed each other's expansion.
    expandRound: routeTab === 'Rounds' ? routeRound : null,
    expandEconRound: routeTab === 'Economy' ? routeRound : null,
    expandUtilRound: routeTab === 'Utility' ? routeRound : null,
    utilKinds: routeTab === 'Utility' ? routeKinds : null,
  });

  // The header `?` targets the ACTIVE tab's guide section — the ONE
  // per-tab help button (Part 8's per-tab ruling): one button in the
  // view header, never one per tab (anti-spam criterion: primary
  // chrome only). MATCH_TAB_SECTIONS is the same table the lockstep
  // test pins, so the target and the documented coverage cannot drift.
  const helpSection = $derived(MATCH_TAB_SECTIONS[tab] || 'understanding-a-match');


  let match = $state(null);
  let summary = $state(null); // MatchSummary row (team names)
  let summaryPending = $state(true); // the summary read has not settled: the team names draw as a placeholder
  let voicePending = $state(true); // the voice read has not settled: its badge slot keeps its width
  let notFound = $state(false); // the match identity settled with no match: the tabs are not drawn
  let rounds = $state([]);
  let scoreboard = $state([]);
  let tab = $state('Overview');
  // The map's logo for the header: the live icons manifest (the same source as the
  // Library rows). A missing logo is null; a logo that fails to load is dropped (logoBroken), so no
  // broken image shows.
  const iconHolder = liveIconManifest();
  let logoBroken = $state('');
  const mapLogo = $derived(match ? mapIconURL(match.map, iconHolder.value) : null);
  // The map's own page (the Maps pillar); null when the stored name is not a valid map id.
  const mapLink = $derived(match ? mapPath(match.map) : null);
  // The logo sits at the window's centre (the header's own centre is the content pane's, which starts
  // right of the 52px sidebar and may lose a scrollbar). logoDx is the measured offset from the header's
  // centre to the window's centre (CSS falls back to -26px); logoClear hides the logo when its centred box
  // would not sit inside the free space between the title and the help button.
  let headerEl = $state(null);
  let logoSlot = $state(null);
  let logoImg = $state(null);
  let logoDx = $state(-26);
  let logoClear = $state(false);
  function measureLogo() {
    if (!headerEl || !logoSlot || !logoImg) return;
    const h = headerEl.getBoundingClientRect();
    const dx = window.innerWidth / 2 - (h.left + h.width / 2);
    logoDx = dx;
    const slot = logoSlot.getBoundingClientRect();
    const w = logoImg.getBoundingClientRect().width; // 0 until the image has loaded (onload re-measures)
    const mid = window.innerWidth / 2;
    logoClear = w > 0 && mid - w / 2 >= slot.left && mid + w / 2 <= slot.right;
  }
  $effect(() => {
    if (!headerEl || !logoSlot) return;
    const ro = new ResizeObserver(() => {
      bumpResizeProbe('match.observer');
      measureLogo();
    });
    ro.observe(headerEl);
    ro.observe(logoSlot);
    window.addEventListener('resize', measureLogo);
    measureLogo();
    return () => {
      ro.disconnect();
      window.removeEventListener('resize', measureLogo);
    };
  });
  $effect(() => {
    // Re-measure when the logo image appears, changes or is dropped.
    void mapLogo;
    void logoBroken;
    if (logoImg) measureLogo();
  });

  let warnings = $state(null); // null = not loaded; then the page {messages,total}
  // Render cap for the warnings list: the DOM NEVER grows unbounded
  // whatever a fetch returns (independent of the store's fetch cap —
  // store.WarningsFetchLimit, same value — belt and braces), and the
  // cap line below states the TRUE remainder (total − shown): no silent
  // truncation, however long the parse's warning list is.
  const WARNINGS_RENDER_CAP = 200;
  // Warnings render directly (no header button): the panel is open by
  // default whenever the match has warnings, and the dismiss X hides it
  // for the rest of this mounted session.
  let warningsDismissed = $state(false);
  // Content notices: the match's map, firearms and grenades Spectra cannot fully
  // use. Read on every open (a notice clears when the CS2 data is read); shown
  // above the import warnings, never mixed into them.
  let contentNotices = $state([]);
  let error = $state('');
  // M4 header badges: voice presence + chat-decrypt key state.
  let voice = $state(null);
  let voiceError = $state('');

  // Analytics (M3): the Rounds tab's Class column left THIS view (W3a —
  // the table opens with its far-left watch column instead), so the
  // per-side buy-class read is not fetched here at all any more — only
  // the round-classes read is warmed through the analytics warm below.
  // The per-player KAST path (combatBySteam + its fetch + the combatError
  // panel) died with the dogfooding conversion (W2) — KAST% is a pinned
  // metric column now.
  // The match's reads are progressive slots (lib/progressive.js): the identity draws the header as soon as
  // it settles, and the summary (team names), the voice presence and the rounds fill in as they arrive. Nothing
  // holds the view for them. The warnings are read only when the match has some (after: the identity). A match
  // switch clears what was shown, so the old match's header never lingers over the new one.
  // The summary row is the one-match GetMatchSummary getter, never the whole library list.
  $effect(() =>
    whileCurrent((isCurrent) => {
      const matchId = id;
      match = null;
      notFound = false;
      summary = null;
      summaryPending = true;
      voice = null;
      voicePending = true;
      warnings = null;
      const reads = progressive({ isCurrent, errText });
      const identity = reads.add('match', () => getMatch(matchId), {
        apply: (m) => {
          match = m || null;
          notFound = !m;
          error = m ? '' : 'Match not found.';
        },
        fail: (msg) => (error = msg),
      });
      reads.add('summary', () => getMatchSummary(matchId), {
        apply: (s) => {
          summary = s || null;
          summaryPending = false;
        },
        fail: (msg) => {
          summaryPending = false;
          error = msg;
        },
      });
      reads.add('voice', () => getVoicePresence(matchId), {
        apply: (v) => {
          voice = v;
          voicePending = false;
          if (v) voiceError = '';
        },
        // The voice badge is optional: its failure is its own line, and the header carries on without it.
        fail: (msg) => {
          voice = null;
          voicePending = false;
          voiceError = msg;
        },
      });
      reads.add('rounds', () => getRounds(matchId), {
        apply: (r) => (rounds = r || []),
        fail: (msg) => (error = msg),
      });
      reads.add('content', () => getContentNotices(matchId), {
        after: identity,
        apply: (n) => (contentNotices = n || []),
        fail: () => (contentNotices = []),
      });
      // The warnings: fetched only when the match has some (a clean match renders no panel at all).
      reads.add('warnings', (m) => (m && m.warningsCount > 0 ? getWarnings(matchId).then((w) => w || { messages: [], total: 0 }) : null), {
        after: identity,
        apply: (w) => (warnings = w),
        fail: (msg) => {
          warnings = { messages: [], total: 0 };
          error = msg;
        },
      });
    }),
  );

  // Tier 1 of the loading ladder (PRODUCT.md "### Defaults"): warm the
  // replay bundle the MOMENT the match screen opens — before "Watch
  // replay" is ever clicked — so the replay usually resolves from
  // memory. Fire-and-forget: never awaited, never gates this view's
  // rendering (Replay's load() awaits the SAME memo, start-if-missing,
  // so a deep link straight to #/replay/:id keeps working). preloadReplay
  // skips the start while a library job is running — warming cached
  // reads mid-import is systematically wasted (preload.js documents the
  // bail-out; its flush listeners are the correctness net either way).
  // App reuses this view across id changes without remounting (see the
  // selection-key comment above), so the effect is keyed on id alone.
  // Fetching here is LOADING, not parsing: the replay sidecar's one-to-one
  // rule governs which subsystem parses the data, not which view may
  // trigger a sanctioned loading-ladder warm.
  $effect(() => {
    preloadReplay(id);
  });

  // Tier 1 of the loading ladder (PRODUCT.md "### Defaults"): warm the
  // per-match ANALYTICS reads (getRoundClasses, getClutches, getKillTags)
  // the MOMENT the match screen opens, so tab switches stop flashing
  // "Loading…" / empty tables. Fire-and-forget: never awaited, never
  // gates rendering; the reads below go through services' cachedRead
  // wrappers, so this warm shares ONE entry per (method, args) with the
  // Combat panels that read the same getters.
  //
  // BAIL-OUT (mirror of preload.js:204-223 libraryJobsActive — READ-ONLY
  // reference, that module owns the replay bundle memo and pulls in the
  // whole preload engine, so the tiny flag is mirrored here): every
  // spectra:* data event clears services' readCache and spectra:job-progress
  // fires every ~100 ms, so warming cached reads mid-import is
  // systematically wasted. subscribeJobProgress hands the CURRENT snapshot
  // to the callback SYNCHRONOUSLY, so `running` is primed before the warm
  // decision below — whatever slips through the first ~100 ms window is
  // dropped by the flush listeners (the correctness net). The subscription
  // is scoped to this effect run and unsubscribed in its cleanup (a
  // component-lifetime registration would outlive every unmount). App
  // reuses this view across id changes without remounting (see the
  // selection-key comment above), so the effect is keyed on id alone —
  // and a falsy id has nothing to warm.
  $effect(() => {
    const mid = id;
    if (!(mid > 0)) return;
    let running = false;
    const off = subscribeJobProgress((snap) => {
      running = !!(snap && snap.size);
    });
    if (running) return off;
    void Promise.allSettled([
      getRoundClasses(mid),
      getClutches(mid),
      getKillTags(mid, ''),
    ]);
    return off;
  });

  // The rows the list actually renders (capped) and the honest
  // remainder the cap line states — both derived from the page, so a
  // caller passing MORE rows than the fetch contract allows still never
  // renders past WARNINGS_RENDER_CAP.
  const shownWarnings = $derived(
    warnings == null ? [] : (warnings.messages || []).slice(0, WARNINGS_RENDER_CAP),
  );
  const warningsHidden = $derived(
    warnings == null ? 0 : Math.max(0, (warnings.total || 0) - shownWarnings.length),
  );

  // A new match (id change) opens on Overview unless the route names a tab, so
  // the previous match's tab never carries over. untrack keeps this effect on
  // the id alone: a route change must not reset the tab (see the next effect).
  $effect(() => {
    void id;
    tab = untrack(() => routeTab) || 'Overview';
  });
  // Deep-linked tab from App's route (#/match/:id/<slug>): select the tab
  // whenever the route carries one, so it also seeds the initial tab on mount
  // before first paint. An EMPTY routeTab is not a reset: it is what the route
  // carries when it leaves this match (App hides the kept view with
  // routeTab='') or when a tab click clears the segment for Overview (selectTab
  // already set `tab`). Writing 'Overview' here re-rendered the whole tab pane
  // on every leave, and again on every return. Returning with the route naming
  // the same tab therefore leaves the tab exactly as it was.
  $effect(() => {
    if (routeTab) tab = routeTab;
  });

  // Scoreboard fetch — ID-KEYED: ONE GetScoreboard call per match, in the
  // store's default order (kills DESC). The Scoreboard panel sorts its own
  // rows; this seed feeds the Rounds tab (team names and sides).
  $effect(() => {
    id;
    let live = true;
    getScoreboard(id, 'match_kills', true)
      .then((sb) => {
        // The ONE place this view's roster rows enter: listedPlayers
        // (lib/players.js — the canonical client-side bot filter; the
        // store already filters GetScoreboard, this is its twin) covers
        // every derivation below — the Rounds tab's team names and sides,
        // the team_<player> names and the per-round side lookups.
        if (live) scoreboard = listedPlayers(sb) || [];
      })
      .catch((e) => {
        if (live) error = errText(e);
      });
    return () => (live = false);
  });

  // The rows the Rounds tab reads (team names, sides). The scoreboard panel sorts its own.
  const viewRows = $derived(scoreboard);

  // The origin path stamped as a fresh replay entry's ?back= return trip
  // (openReplay below) — Replay's exit resolves it to this tab (plain
  // #/match/:id for Overview).
  function backPath() {
    return tab === 'Overview' ? `match/${id}` : `match/${id}/${matchTabSlug(tab)}`;
  }

  // Player entry → THE event browser with the camera on that player. The
  // Overview cards, rosters and scoreboard panels open the replay themselves
  // (they follow the player the row or card names). back + follow are
  // navigation context, NOT a landmark filter.
  function openReplay() {
    // Keep-alive expand: the dock's one canonical path (same function the
    // mini-panel's click uses) — replayHash() below is only for a FRESH
    // entry (no instance alive), where the entry query is the point.
    if (expandReplay) {
      expandReplay();
      return;
    }
    nav(replayHash(id, {}, { back: backPath() }));
  }


  // Tab switch: the active tab mirrors itself in the URL so every tab is
  // deep-linkable (#/match/:id/<slug>, slugs from MATCH_TABS in
  // lib/router.js). The default Overview tab keeps the plain #/match/:id
  // form (that is the URL-cleanup case — plain parses back to Overview),
  // and writing the segment always produces a hashchange, so drill-downs
  // that target another tab (nav('/match/:id/economy')) are never a
  // no-op while a different tab is visible. The hashchange re-parses to
  // the same route.name, so this view never remounts — only routeTab
  // changes, which the effect above applies.
  function selectTab(t) {
    tab = t;
    nav(t === 'Overview' ? `/match/${id}` : `/match/${id}/${matchTabSlug(t)}`);
  }

  // Team display names for the scoreline header and the roster headings:
  // the demo's clan names when the extract recorded them, else a
  // player-derived `team_<player>` name per side (see lib/teams.js).
  // These label the TEAMS (final sides) — never the sides themselves.
  const teams = $derived(
    teamNames({
      ctName: summary?.ctName || '',
      tName: summary?.tName || '',
      players: viewRows,
    }),
  );

  function teamCls(finalSide) {
    return teamClass(finalSide);
  }

</script>

<LoadBox tag="div" class="view" busy={false} name="view:match">
  {#if voiceError}
    <p class="error" role="alert">
      {voiceError}
      <button class="btn small ghost" aria-label={S.common.dismissErrorLine} title={S.common.dismissErrorLine} onclick={() => (voiceError = '')}><span class="codicon codicon-close" aria-hidden="true"></span></button>
    </p>
  {/if}
  {#if error}
    <!-- In-place dismissal: the ✕ clears the state variable itself (the
         id-keyed effect below re-arms it on the next match load). -->
    <p class="error" role="alert">
      {error}
      <button class="btn small" aria-label={S.match.dismissError} onclick={() => (error = '')}>
        <span class="codicon codicon-close"></span>
      </button>
    </p>
  {/if}

  {#if match}
    <header class="view-header match-header" bind:this={headerEl}>
      <div>
        <h1>
          <span class={teamCls('ct')}>{#if summaryPending}<span class="match-pending-name" role="img" aria-label={S.profiles.p1PendingLabel}></span>{:else}{teams.ct}{/if}</span>
          <span class="score">{match.scoreCT}–{match.scoreT}</span>
          <span class={teamCls('t')}>{#if summaryPending}<span class="match-pending-name" role="img" aria-label={S.profiles.p1PendingLabel}></span>{:else}{teams.t}{/if}</span>
        </h1>
        <!-- The view's primary action: the FIRST cell of the meta line
             below the team names/scoreline — far LEFT, with the line's
             details following to its right (the component-scoped rule at
             the end of this file zeroes the global .match-replay
             auto-margin that used to park it on the right). It carries
             the play codicon and a size bump (.match-replay), so it
             still reads as the primary action without costing a line of
             its own. It launches at NO tick — a plain fresh entry (or the
             keep-alive expand), via openReplay below. Tickrate, voice
             presence and parser version were in the Details tab, now removed;
             only the encrypted-chat key state stays up here. -->
        <p class="muted match-sub">
          <button
            class="btn primary match-replay"
            title={expandReplay
              ? S.match.replayReturnTitle
              : S.match.replayWatchTitle}
            onclick={openReplay}
          >
            <span class="codicon codicon-play" aria-hidden="true"></span> {S.match.watchReplay}
          </button>
          {#if mapLink}
            <button type="button" class="btn small ghost match-map" title={S.fill(S.maps.openMapTitle, { map: match.map })} onclick={() => nav(mapLink)}>{match.map}</button>
          {:else}
            {match.map || '—'}
          {/if}
          · {fmtDuration(match.playbackTimeS)}
          {S.match.patchLabel} {fmtPatch(match.patchVersion)}
          · <StatusChip status={match.status || 'ready'} title={match.error || ''} />
          <span class={["voice-slot", { pending: voicePending }]}>
            {#if voice && voice.chatLocked}
              <span
                class="chip voice-badge idle"
                title={S.match.encryptedChatTitle}
                ><span class="codicon codicon-lock"></span></span
              >
            {/if}
          </span>
        </p>
      </div>
      <!-- The map's logo (the same source as the Library rows) at the WINDOW's centre. The wrapper is the
           free space between the title and the help button (it takes that space, so the help button stays
           at the right end); the image is absolutely placed against the header (no added height), centred
           on the window by the measured logoDx, and hidden (visibility) when its box would not fit inside
           the free space, so it never covers the title or the help button. -->
      <div class="match-logo" bind:this={logoSlot}>
        {#if mapLogo && mapLogo !== logoBroken}
          <img
            bind:this={logoImg}
            src={mapLogo}
            alt={match.map}
            class={{ clear: logoClear }}
            style:--logo-dx="{logoDx}px"
            onload={measureLogo}
            onerror={() => (logoBroken = mapLogo)}
          />
        {/if}
      </div>
      <!-- The view's help affordance (HelpButton.svelte): ONE `?` in
           the header, right of the logo, targeting the section of
           the tab you are on (helpSection above — per-tab, one button). -->
      <HelpButton section={helpSection} {openDocs} />
    </header>

    {#if contentNotices.length > 0}
      <div class="panel content-panel" role="alert">
        <h2>{S.match.contentTitle}</h2>
        <ul class="warning-list content-list">
          {#each contentNotices as n (n.kind + ':' + n.name)}
            <li>{contentNoticeText(n)}</li>
          {/each}
        </ul>
      </div>
    {/if}

    <!-- Warnings: no button — the panel is present iff the match has
         warnings (fetched on load), open until dismissed. -->
    {#if match.warningsCount > 0 && !warningsDismissed}
      <div class="panel warnings-panel">
        <div class="row-between">
          <h2>{S.match.importWarnings}</h2>
          <button class="btn small" aria-label={S.match.dismissWarnings} onclick={() => (warningsDismissed = true)}>
            <span class="codicon codicon-close"></span>
          </button>
        </div>
        {#if warnings == null}
          <p class="muted" role="status"><PendingDot box /></p>
        {:else if warnings.messages.length === 0}
          <p class="muted" role="status">{S.match.warningsNone}</p>
        {:else}
          <ul class="warning-list">
            {#each shownWarnings as w, i (i)}
              <li>{w}</li>
            {/each}
          </ul>
          {#if warningsHidden > 0}
            <p class="muted">{S.fill(S.match.warningsMore, { n: fmtInt(warningsHidden) })}</p>
          {/if}
        {/if}
      </div>
    {/if}

  {/if}

  {#if !notFound}
    <!-- The Match view's area below the header: the placed component(s) when
         the user has used one as their view, else the default tab set. -->
    <SurfaceView surface="match-view" context={panelContext} {nav}>
      {#snippet fallback()}
        <ComponentFrame
          component={MatchTabs}
          context={panelContext}
          props={tabsProps}
          {nav}
        />
      {/snippet}
    </SurfaceView>
  {/if}
</LoadBox>

<style>
  /* Watch replay sits at the FAR LEFT of the .match-sub meta row (its
     first flex child — the details follow to its right). The global
     .match-replay rule in public/style.css carries `margin-left: auto`,
     which parks it at the RIGHT end of that flex row; this component-
     scoped override zeroes it for THIS row only instead of editing the
     shared rule (public/style.css stays the design worker's file, and
     the right-parked layout remains available to any other host).
     Component CSS is injected after the global sheet and this selector
     is more specific, so it wins. */
  .match-sub .match-replay {
    margin-left: 0;
  }
  /* A read that has not settled holds its width, so the line does not jump when it arrives. */
  .match-pending-name {
    display: inline-block;
    min-width: 6em;
    height: 0.8em;
    border-radius: 3px;
    vertical-align: middle;
    background: currentColor;
    opacity: 0.12;
  }
  .voice-slot.pending {
    display: inline-block;
    min-width: 1.6em;
  }
  /* The map logo. The wrapper is the header's free space between the title and the help button (flex: 1,
     so the help button stays at the right end). The image is absolute against the header, which is
     positioned, so it adds no height and scrolls with the header. Its centre sits at left 50% + logoDx:
     the header's centre plus the measured offset to the window's centre (-26px = half the 52px sidebar,
     the fallback). It is hidden (visibility) until measured to fit inside the free space. */
  .match-header {
    position: relative;
  }
  .match-logo {
    flex: 1;
    min-width: 0;
    align-self: stretch;
  }
  .match-logo img {
    position: absolute;
    top: 0;
    left: calc(50% + var(--logo-dx, -26px));
    transform: translateX(-50%);
    height: 100%;
    width: auto;
    max-width: none;
    visibility: hidden;
    pointer-events: none;
  }
  .match-logo img.clear {
    visibility: visible;
  }
</style>
